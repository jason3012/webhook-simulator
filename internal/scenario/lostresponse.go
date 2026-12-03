package scenario

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/jason3012/webhook-simulator/internal/delivery"
	"github.com/jason3012/webhook-simulator/internal/fixture"
	"github.com/jason3012/webhook-simulator/internal/sqlitestore"
	"github.com/jason3012/webhook-simulator/internal/transport"
)

const SchemaVersion = "hookshift.verify.v1"

type Assertion struct {
	Name     string `json:"name"`
	Expected int    `json:"expected"`
	Actual   int    `json:"actual"`
	Passed   bool   `json:"passed"`
}

type Verification struct {
	SchemaVersion string              `json:"schema_version"`
	Scenario      string              `json:"scenario"`
	Path          string              `json:"path"`
	Seed          int64               `json:"seed"`
	Passed        bool                `json:"passed"`
	Deliveries    []delivery.Snapshot `json:"deliveries"`
	Requests      int                 `json:"requests"`
	Receipts      int                 `json:"receipts"`
	Shipments     int                 `json:"shipments"`
	Assertions    []Assertion         `json:"assertions"`
	Attempts      []AttemptEvidence   `json:"attempt_log,omitempty"`
	Arrivals      []string            `json:"receiver_log,omitempty"`
}

type AttemptEvidence struct {
	DeliveryID string `json:"delivery_id"`
	Worker     string `json:"worker"`
	Tick       int64  `json:"tick"`
	Outcome    string `json:"outcome"`
}

type run struct {
	sender    *sql.DB
	receiver  *sql.DB
	server    *http.Server
	listener  net.Listener
	client    *transport.Client
	dir       string
	temporary bool
	shipping  shippingBarrier
}

func VerifyLostResponse(ctx context.Context, seed int64, path, stateDir string) (Verification, error) {
	return runOrder(ctx, seed, stateDir, false, func(delivery.Snapshot) (string, error) { return path, nil })
}

func PlayLostResponse(ctx context.Context, seed int64, choose func(delivery.Snapshot) (string, error)) (Verification, error) {
	return runOrder(ctx, seed, "", false, choose)
}

func VerifyTutorial(ctx context.Context, seed int64) (Verification, error) {
	return runOrder(ctx, seed, "", true, func(delivery.Snapshot) (string, error) { return "tutorial", nil })
}

func runOrder(ctx context.Context, seed int64, stateDir string, tutorial bool, choose func(delivery.Snapshot) (string, error)) (Verification, error) {
	runtime, err := startRun(stateDir, !tutorial)
	if err != nil {
		return Verification{}, err
	}
	defer runtime.close()
	route := "http://" + runtime.listener.Addr().String() + "/shipping"
	payload := fmt.Sprintf(`{"order_id":"order-%d"}`, seed)
	primaryID, err := sqlitestore.Publish(ctx, runtime.sender, fmt.Sprintf("event-%d", seed), payload, "shipping", route, 0, 3)
	if err != nil {
		return Verification{}, err
	}
	primary, err := runtime.attempt(ctx, primaryID, 0)
	if err != nil {
		return Verification{}, err
	}
	var path string
	if _, hooked := ctx.Value(decisionKey{}).(decisionFunc); hooked {
		var fresh bool
		fresh, err = runtime.decide(ctx, false)
		path = "stable-retry"
		if fresh {
			path = "fresh-event"
		}
	} else {
		path, err = choose(primary)
	}
	if err != nil {
		return Verification{}, err
	}
	deliveryIDs := []string{primaryID}
	switch path {
	case "tutorial":
	case "stable-retry", "success", "":
		primary, err = runtime.attempt(ctx, primaryID, 1)
	case "fresh-event":
		freshID, publishErr := sqlitestore.Publish(ctx, runtime.sender, fmt.Sprintf("event-%d-fresh", seed), payload, "shipping", route, 1, 3)
		if publishErr != nil {
			return Verification{}, publishErr
		}
		deliveryIDs = append(deliveryIDs, freshID)
		if _, err = runtime.attempt(ctx, freshID, 1); err == nil {
			_, err = runtime.attempt(ctx, freshID, 2)
		}
	default:
		return Verification{}, fmt.Errorf("unknown lost-response path %q", path)
	}
	if err != nil {
		return Verification{}, err
	}
	snapshots := make([]delivery.Snapshot, 0, len(deliveryIDs))
	for _, id := range deliveryIDs {
		snapshot, snapshotErr := sqlitestore.GetSnapshot(ctx, runtime.sender, id)
		if snapshotErr != nil {
			return Verification{}, snapshotErr
		}
		snapshots = append(snapshots, snapshot)
	}
	requests, receipts, shipments, err := sqlitestore.ReceiverCounts(ctx, runtime.receiver)
	if err != nil {
		return Verification{}, err
	}
	result := Verification{
		SchemaVersion: SchemaVersion,
		Scenario:      "lost-response",
		Path:          path,
		Seed:          seed,
		Deliveries:    snapshots,
		Requests:      requests,
		Receipts:      receipts,
		Shipments:     shipments,
	}
	if tutorial {
		result.Scenario = "tutorial"
		result.Assertions = []Assertion{
			assert("receiver requests", 1, requests),
			assert("receiver receipts", 1, receipts),
			assert("shipments", 1, shipments),
			assert("sender delivered", 1, boolInt(primary.Status == delivery.Delivered)),
		}
	} else if path == "fresh-event" {
		result.Assertions = []Assertion{
			assert("delivery IDs", 2, len(deliveryIDs)),
			assert("unique business effects", 1, shipments),
			assert("fresh publish avoided", 1, 0),
		}
	} else {
		result.Assertions = []Assertion{
			assert("receiver requests", 2, requests),
			assert("receiver receipts", 1, receipts),
			assert("unique business effects", 1, shipments),
			assert("sender delivered", 1, boolInt(primary.Status == delivery.Delivered)),
		}
	}
	result.Passed = true
	for _, assertion := range result.Assertions {
		result.Passed = result.Passed && assertion.Passed
	}
	err = runtime.addEvidence(ctx, &result)
	return result, err
}

func assert(name string, expected, actual int) Assertion {
	return Assertion{Name: name, Expected: expected, Actual: actual, Passed: expected == actual}
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func startRun(stateDir string, dropFirstResponse bool) (*run, error) {
	return startRunWithReceiver(stateDir, func(db *sql.DB) http.Handler {
		return fixture.NewScenarioReceiver(db).Handler(dropFirstResponse)
	})
}

func startRunWithReceiver(stateDir string, handler func(*sql.DB) http.Handler) (*run, error) {
	dir := stateDir
	temporary := false
	var err error
	if dir == "" {
		dir, err = os.MkdirTemp("", "hookshift-lost-response-")
		temporary = true
		if err != nil {
			return nil, err
		}
	} else if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	sender, err := sqlitestore.Open(filepath.Join(dir, "sender.db"))
	if err != nil {
		return nil, err
	}
	receiverDB, err := sqlitestore.Open(filepath.Join(dir, "receiver.db"))
	if err != nil {
		sender.Close()
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		sender.Close()
		receiverDB.Close()
		return nil, err
	}
	server := &http.Server{Handler: handler(receiverDB), ReadHeaderTimeout: time.Second}
	go func() {
		if serveErr := server.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			fmt.Fprintln(os.Stderr, "hookshift fixture:", serveErr)
		}
	}()
	return &run{sender: sender, receiver: receiverDB, server: server, listener: listener,
		client: transport.NewClient(2 * time.Second), dir: dir, temporary: temporary}, nil
}

func (runtime *run) attempt(ctx context.Context, deliveryID string, tick int64) (delivery.Snapshot, error) {
	claim, err := sqlitestore.ClaimDelivery(ctx, runtime.sender, deliveryID, "worker-1", tick, 5)
	if err != nil {
		return delivery.Snapshot{}, err
	}
	return runtime.sendClaim(ctx, claim, tick)
}

func (runtime *run) sendClaim(ctx context.Context, claim delivery.Claim, tick int64) (delivery.Snapshot, error) {
	status, retryAfter, sendErr := runtime.client.SendWithRetryAfter(ctx, claim.Route, claim.DeliveryID, claim.Payload)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(tick) * time.Second)
	if err := sqlitestore.CompleteWithCooldown(ctx, runtime.sender, claim, tick, status, sendErr, delivery.RetryAfter(retryAfter, now)); err != nil {
		return delivery.Snapshot{}, err
	}
	return sqlitestore.GetSnapshot(ctx, runtime.sender, claim.DeliveryID)
}

func (runtime *run) close() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = runtime.server.Shutdown(ctx)
	_ = runtime.sender.Close()
	_ = runtime.receiver.Close()
	if runtime.temporary {
		_ = os.RemoveAll(runtime.dir)
	}
}

func EncodeJSON(result Verification) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(result)
}

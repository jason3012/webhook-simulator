package scenario

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/jason3012/webhook-simulator/internal/delivery"
	"github.com/jason3012/webhook-simulator/internal/sqlitestore"
)

var CampaignIncidents = []string{
	"receiver-offline",
	"lost-response",
	"broken-destination",
	"worker-crash",
	"stale-worker",
	"replay-race",
	"rate-limit",
	"slow-destination",
	"partial-fanout",
	"poisonous-event",
	"ordered-state",
	"retry-storm",
}

func VerifyCampaign(ctx context.Context, incident string, seed int64, path string) (Verification, error) {
	switch incident {
	case "lost-response":
		if path == "canonical" || path == "" {
			path = "stable-retry"
		} else if path == "losing" {
			path = "fresh-event"
		}
		return VerifyLostResponse(ctx, seed, path, "")
	case "receiver-offline":
		return campaignOffline(ctx, seed, path == "losing")
	case "broken-destination":
		return campaignBrokenRoute(ctx, seed, path == "losing")
	case "partial-fanout":
		return verifyPartialFanout(ctx, seed, path == "losing")
	case "stale-worker", "rate-limit":
		if path == "losing" {
			return verifyCampaignState(ctx, incident, seed, true)
		}
		return VerifyPreview(ctx, incident, seed)
	case "worker-crash", "replay-race",
		"slow-destination", "poisonous-event", "ordered-state", "retry-storm":
		return verifyCampaignState(ctx, incident, seed, path == "losing")
	default:
		return Verification{}, fmt.Errorf("unknown campaign incident %q", incident)
	}
}

func verifyCampaignState(ctx context.Context, incident string, seed int64, losing bool) (Verification, error) {
	db, cleanup, err := campaignDB()
	if err != nil {
		return Verification{}, err
	}
	defer cleanup()
	var snapshots []delivery.Snapshot
	var assertions []Assertion
	switch incident {
	case "worker-crash":
		snapshots, assertions, err = campaignWorkerCrash(ctx, db, seed, losing)
	case "stale-worker":
		snapshots, assertions, err = campaignStaleLosing(ctx, db, seed)
	case "replay-race":
		snapshots, assertions, err = campaignReplayRace(ctx, db, seed, losing)
	case "rate-limit":
		snapshots, assertions, err = campaignRateLosing(ctx, db, seed)
	case "slow-destination":
		snapshots, assertions, err = campaignSlowDestination(ctx, db, seed, losing)
	case "poisonous-event":
		snapshots, assertions, err = campaignPoison(ctx, db, seed, losing)
	case "ordered-state":
		snapshots, assertions, err = campaignOrdered(ctx, db, seed, losing)
	case "retry-storm":
		snapshots, assertions, err = campaignStorm(ctx, db, seed, losing)
	}
	if err != nil {
		return Verification{}, err
	}
	path := "canonical"
	if losing {
		path = "losing"
	}
	result := previewResult(incident, seed, snapshots, assertions)
	result.Path = path
	return result, nil
}

func campaignOffline(ctx context.Context, seed int64, losing bool) (Verification, error) {
	var restored atomic.Bool
	runtime, err := startRouteIncident(func(*http.Request) int {
		if restored.Load() {
			return http.StatusNoContent
		}
		return http.StatusServiceUnavailable
	})
	if err != nil {
		return Verification{}, err
	}
	defer runtime.close()
	db := runtime.sender
	max := 3
	if losing {
		max = 2
	}
	id, err := sqlitestore.Publish(ctx, db, eventID(seed), `{}`, "shipping", runtime.route("/shipping"), 0, max)
	if err != nil {
		return Verification{}, err
	}
	for _, tick := range []int64{0, 1} {
		if _, err := runtime.attempt(ctx, id, tick); err != nil {
			return Verification{}, err
		}
	}
	if !losing {
		restored.Store(true)
		if _, err := runtime.attempt(ctx, id, 3); err != nil {
			return Verification{}, err
		}
	}
	snapshot, err := sqlitestore.GetSnapshot(ctx, db, id)
	if err != nil {
		return Verification{}, err
	}
	return runtime.verifyReceiver(ctx, "receiver-offline", seed, losing, []delivery.Snapshot{snapshot}, 3, 1,
		assert("accepted order delivered after recovery", 1, boolInt(snapshot.Status == delivery.Delivered)))
}

func campaignBrokenRoute(ctx context.Context, seed int64, losing bool) (Verification, error) {
	runtime, err := startRouteIncident(func(r *http.Request) int {
		if r.URL.Path == "/shipping" {
			return http.StatusNoContent
		}
		return http.StatusNotFound
	})
	if err != nil {
		return Verification{}, err
	}
	defer runtime.close()
	db := runtime.sender
	id, err := sqlitestore.Publish(ctx, db, eventID(seed), `{}`, "shipping", runtime.route("/wrong"), 0, 3)
	if err != nil {
		return Verification{}, err
	}
	snapshot, err := runtime.attempt(ctx, id, 0)
	if err != nil {
		return Verification{}, err
	}
	if !losing {
		if err := sqlitestore.RepairDestination(ctx, db, "shipping", runtime.route("/shipping")); err != nil {
			return Verification{}, err
		}
		if reopened, err := sqlitestore.ReopenTerminal(ctx, db, id, 1); err != nil || !reopened {
			return Verification{}, fmt.Errorf("reopen route failure: %v", err)
		}
		snapshot, err = runtime.attempt(ctx, id, 1)
		if err != nil {
			return Verification{}, err
		}
	}
	var firstStatus int
	if err := db.QueryRowContext(ctx, "SELECT http_status FROM attempts WHERE delivery_id = ? AND attempt_number = 1", id).Scan(&firstStatus); err != nil {
		return Verification{}, err
	}
	return runtime.verifyReceiver(ctx, "broken-destination", seed, losing, []delivery.Snapshot{snapshot}, 2, 1,
		assert("same delivery repaired", 1, boolInt(snapshot.Status == delivery.Delivered)),
		assert("original HTTP status preserved", http.StatusNotFound, firstStatus))
}

func campaignWorkerCrash(ctx context.Context, db *sql.DB, seed int64, losing bool) ([]delivery.Snapshot, []Assertion, error) {
	id, err := sqlitestore.Publish(ctx, db, eventID(seed), `{}`, "shipping", "fixture://shipping", 0, 3)
	if err != nil {
		return nil, nil, err
	}
	if _, err := sqlitestore.ClaimDelivery(ctx, db, id, "worker-a", 0, 5); err != nil {
		return nil, nil, err
	}
	if !losing {
		if _, err := sqlitestore.RecoverExpired(ctx, db, 6); err != nil {
			return nil, nil, err
		}
		claim, err := sqlitestore.ClaimDelivery(ctx, db, id, "worker-b", 6, 5)
		if err != nil {
			return nil, nil, err
		}
		if err := sqlitestore.Complete(ctx, db, claim, 6, 204, nil); err != nil {
			return nil, nil, err
		}
	}
	snapshot, err := sqlitestore.GetSnapshot(ctx, db, id)
	return []delivery.Snapshot{snapshot}, []Assertion{assert("replacement delivered persisted claim", 1, boolInt(snapshot.Status == delivery.Delivered))}, err
}

func campaignReplayRace(ctx context.Context, db *sql.DB, seed int64, losing bool) ([]delivery.Snapshot, []Assertion, error) {
	id, err := sqlitestore.Publish(ctx, db, eventID(seed), `{}`, "shipping", "fixture://shipping", 5, 3)
	if err != nil {
		return nil, nil, err
	}
	_, _ = sqlitestore.ReplayNow(ctx, db, id, 0)
	_, _ = sqlitestore.ReplayNow(ctx, db, id, 0)
	claim, err := sqlitestore.ClaimDelivery(ctx, db, id, "worker", 0, 5)
	if err != nil {
		return nil, nil, err
	}
	if err := sqlitestore.Complete(ctx, db, claim, 0, 204, nil); err != nil {
		return nil, nil, err
	}
	if losing {
		if _, err := sqlitestore.Publish(ctx, db, eventID(seed)+"-fresh", `{}`, "shipping", "fixture://shipping", 0, 3); err != nil {
			return nil, nil, err
		}
	}
	snapshots, err := sqlitestore.ListSnapshots(ctx, db)
	return snapshots, []Assertion{assert("one logical delivery", 1, len(snapshots)), assert("one reserved attempt", 1, snapshots[0].Attempts)}, err
}

func campaignSlowDestination(ctx context.Context, db *sql.DB, seed int64, losing bool) ([]delivery.Snapshot, []Assertion, error) {
	shipping, err := sqlitestore.Publish(ctx, db, eventID(seed)+"-shipping", `{}`, "shipping", "fixture://slow", 0, 3)
	if err != nil {
		return nil, nil, err
	}
	inventory, err := sqlitestore.Publish(ctx, db, eventID(seed)+"-inventory", `{}`, "inventory", "fixture://inventory", 0, 3)
	if err != nil {
		return nil, nil, err
	}
	shippingClaim, err := sqlitestore.ClaimDelivery(ctx, db, shipping, "worker-a", 0, 10)
	if err != nil {
		return nil, nil, err
	}
	if !losing {
		inventoryClaim, err := sqlitestore.ClaimDelivery(ctx, db, inventory, "worker-b", 0, 5)
		if err != nil {
			return nil, nil, err
		}
		if err := sqlitestore.Complete(ctx, db, inventoryClaim, 0, 204, nil); err != nil {
			return nil, nil, err
		}
		if err := sqlitestore.Complete(ctx, db, shippingClaim, 4, 204, nil); err != nil {
			return nil, nil, err
		}
	}
	snapshots, err := sqlitestore.ListSnapshots(ctx, db)
	inventoryDelivered := 0
	for _, snapshot := range snapshots {
		if snapshot.DeliveryID == inventory && snapshot.Status == delivery.Delivered {
			inventoryDelivered = 1
		}
	}
	return snapshots, []Assertion{assert("healthy destination met lag bound", 1, inventoryDelivered)}, err
}

func campaignPoison(ctx context.Context, db *sql.DB, seed int64, losing bool) ([]delivery.Snapshot, []Assertion, error) {
	original, err := sqlitestore.Publish(ctx, db, eventID(seed), `{"schema":0}`, "shipping", "fixture://shipping", 0, 3)
	if err != nil {
		return nil, nil, err
	}
	claim, err := sqlitestore.ClaimDelivery(ctx, db, original, "worker", 0, 5)
	if err != nil {
		return nil, nil, err
	}
	if err := sqlitestore.Complete(ctx, db, claim, 0, 422, nil); err != nil {
		return nil, nil, err
	}
	if _, err := sqlitestore.Quarantine(ctx, db, original, "unsupported schema"); err != nil {
		return nil, nil, err
	}
	if !losing {
		corrected, err := sqlitestore.Publish(ctx, db, eventID(seed)+"-corrected", `{"schema":1}`, "shipping", "fixture://shipping", 1, 3)
		if err != nil {
			return nil, nil, err
		}
		claim, err = sqlitestore.ClaimDelivery(ctx, db, corrected, "worker", 1, 5)
		if err != nil {
			return nil, nil, err
		}
		if err := sqlitestore.Complete(ctx, db, claim, 1, 204, nil); err != nil {
			return nil, nil, err
		}
	}
	snapshots, err := sqlitestore.ListSnapshots(ctx, db)
	delivered := 0
	quarantined := 0
	for _, snapshot := range snapshots {
		delivered += boolInt(snapshot.Status == delivery.Delivered)
		if snapshot.DeliveryID == original && snapshot.Status == delivery.Quarantined {
			quarantined = 1
		}
	}
	return snapshots, []Assertion{assert("invalid audit retained", 1, quarantined), assert("corrected event delivered", 1, delivered)}, err
}

func campaignOrdered(ctx context.Context, db *sql.DB, seed int64, losing bool) ([]delivery.Snapshot, []Assertion, error) {
	v2, err := sqlitestore.Publish(ctx, db, eventID(seed)+"-v2", `{"version":2}`, "inventory", "fixture://inventory", 0, 3)
	if err != nil {
		return nil, nil, err
	}
	claim, err := sqlitestore.ClaimDelivery(ctx, db, v2, "worker", 0, 5)
	if err != nil {
		return nil, nil, err
	}
	if err := sqlitestore.Complete(ctx, db, claim, 0, 409, nil); err != nil {
		return nil, nil, err
	}
	if !losing {
		v1, err := sqlitestore.Publish(ctx, db, eventID(seed)+"-v1", `{"version":1}`, "inventory", "fixture://inventory", 1, 3)
		if err != nil {
			return nil, nil, err
		}
		claim, err = sqlitestore.ClaimDelivery(ctx, db, v1, "worker", 1, 5)
		if err != nil {
			return nil, nil, err
		}
		if err := sqlitestore.Complete(ctx, db, claim, 1, 204, nil); err != nil {
			return nil, nil, err
		}
		if _, err := sqlitestore.ReopenTerminal(ctx, db, v2, 2); err != nil {
			return nil, nil, err
		}
		claim, err = sqlitestore.ClaimDelivery(ctx, db, v2, "worker", 2, 5)
		if err != nil {
			return nil, nil, err
		}
		if err := sqlitestore.Complete(ctx, db, claim, 2, 204, nil); err != nil {
			return nil, nil, err
		}
	}
	snapshots, err := sqlitestore.ListSnapshots(ctx, db)
	delivered := 0
	for _, snapshot := range snapshots {
		delivered += boolInt(snapshot.Status == delivery.Delivered)
	}
	return snapshots, []Assertion{assert("ordered changes delivered", 2, delivered)}, err
}

func campaignStorm(ctx context.Context, db *sql.DB, seed int64, losing bool) ([]delivery.Snapshot, []Assertion, error) {
	var inventoryID string
	for index := 0; index < 6; index++ {
		destination := "shipping"
		if index == 5 {
			destination = "inventory"
		}
		id, err := sqlitestore.Publish(ctx, db, fmt.Sprintf("%s-%d", eventID(seed), index), `{}`, destination, "fixture://"+destination, 0, 3)
		if err != nil {
			return nil, nil, err
		}
		if destination == "inventory" {
			inventoryID = id
		}
	}
	if !losing {
		claim, err := sqlitestore.ClaimDelivery(ctx, db, inventoryID, "worker", 0, 5)
		if err != nil {
			return nil, nil, err
		}
		if err := sqlitestore.Complete(ctx, db, claim, 0, 204, nil); err != nil {
			return nil, nil, err
		}
		for {
			claim, err := sqlitestore.ClaimNext(ctx, db, "worker", 0, 5)
			if errors.Is(err, delivery.ErrNoEligibleDelivery) {
				break
			}
			if err != nil {
				return nil, nil, err
			}
			if err := sqlitestore.Complete(ctx, db, claim, 0, 204, nil); err != nil {
				return nil, nil, err
			}
		}
	}
	snapshots, err := sqlitestore.ListSnapshots(ctx, db)
	inventoryDelivered := 0
	for _, snapshot := range snapshots {
		if snapshot.DeliveryID == inventoryID && snapshot.Status == delivery.Delivered {
			inventoryDelivered = 1
		}
	}
	return snapshots, []Assertion{assert("healthy destination protected", 1, inventoryDelivered)}, err
}

func campaignStaleLosing(ctx context.Context, db *sql.DB, seed int64) ([]delivery.Snapshot, []Assertion, error) {
	snapshots, assertions, err := campaignWorkerCrash(ctx, db, seed, true)
	if err == nil {
		assertions = []Assertion{assert("new owner success preserved", 1, boolInt(snapshots[0].Status == delivery.Delivered))}
	}
	return snapshots, assertions, err
}

func campaignRateLosing(ctx context.Context, db *sql.DB, seed int64) ([]delivery.Snapshot, []Assertion, error) {
	id, err := sqlitestore.Publish(ctx, db, eventID(seed), `{}`, "shipping", "fixture://shipping", 0, 3)
	if err != nil {
		return nil, nil, err
	}
	claim, err := sqlitestore.ClaimDelivery(ctx, db, id, "worker", 0, 5)
	if err != nil {
		return nil, nil, err
	}
	if err := sqlitestore.Complete(ctx, db, claim, 0, 429, nil); err != nil {
		return nil, nil, err
	}
	snapshot, err := sqlitestore.GetSnapshot(ctx, db, id)
	return []delivery.Snapshot{snapshot}, []Assertion{assert("cohort completed", 1, boolInt(snapshot.Status == delivery.Delivered))}, err
}

func campaignDB() (*sql.DB, func(), error) {
	dir, err := os.MkdirTemp("", "hookshift-campaign-")
	if err != nil {
		return nil, nil, err
	}
	db, err := sqlitestore.Open(filepath.Join(dir, "sender.db"))
	if err != nil {
		os.RemoveAll(dir)
		return nil, nil, err
	}
	return db, func() { db.Close(); os.RemoveAll(dir) }, nil
}

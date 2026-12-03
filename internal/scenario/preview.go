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
	"github.com/jason3012/webhook-simulator/internal/fixture"
	"github.com/jason3012/webhook-simulator/internal/sqlitestore"
)

func VerifyPreview(ctx context.Context, incident string, seed int64) (Verification, error) {
	switch incident {
	case "stale-worker":
		return verifyStaleWorker(ctx, seed)
	case "rate-limit":
		return verifyRateLimit(ctx, seed)
	case "partial-fanout":
		return verifyPartialFanout(ctx, seed)
	default:
		return Verification{}, errors.New("unknown preview incident")
	}
}

func verifyStaleWorker(ctx context.Context, seed int64) (Verification, error) {
	db, cleanup, err := previewDB()
	if err != nil {
		return Verification{}, err
	}
	defer cleanup()
	id, err := sqlitestore.Publish(ctx, db, eventID(seed), `{}`, "shipping", "fixture://shipping", 0, 3)
	if err != nil {
		return Verification{}, err
	}
	workerA, err := sqlitestore.ClaimDelivery(ctx, db, id, "worker-a", 0, 5)
	if err != nil {
		return Verification{}, err
	}
	recovered, err := sqlitestore.RecoverExpired(ctx, db, 6)
	if err != nil {
		return Verification{}, err
	}
	workerB, err := sqlitestore.ClaimDelivery(ctx, db, id, "worker-b", 6, 5)
	if err != nil {
		return Verification{}, err
	}
	if err := sqlitestore.Complete(ctx, db, workerB, 6, 204, nil); err != nil {
		return Verification{}, err
	}
	staleErr := sqlitestore.Complete(ctx, db, workerA, 6, 503, nil)
	snapshot, err := sqlitestore.GetSnapshot(ctx, db, id)
	if err != nil {
		return Verification{}, err
	}
	assertions := []Assertion{
		assert("expired claims recovered", 1, int(recovered)),
		assert("stale completion rejected", 1, boolInt(staleErr != nil)),
		assert("new owner success preserved", 1, boolInt(snapshot.Status == delivery.Delivered)),
		assert("attempt history", 2, snapshot.Attempts),
	}
	return previewResult("stale-worker", seed, []delivery.Snapshot{snapshot}, assertions), nil
}

func verifyRateLimit(ctx context.Context, seed int64) (Verification, error) {
	var seen atomic.Bool
	runtime, err := startRunWithReceiver("", func(db *sql.DB) http.Handler {
		healthy := fixture.NewScenarioReceiver(db).Handler(false)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if seen.Swap(true) {
				healthy.ServeHTTP(w, r)
				return
			}
			if err := sqlitestore.JournalRejectedRequest(r.Context(), db, r.Header.Get("Webhook-Delivery-ID")); err != nil {
				http.Error(w, "journal unavailable", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Retry-After", "5")
			w.WriteHeader(http.StatusTooManyRequests)
		})
	})
	if err != nil {
		return Verification{}, err
	}
	defer runtime.close()
	route := "http://" + runtime.listener.Addr().String() + "/shipping"
	id, err := sqlitestore.Publish(ctx, runtime.sender, eventID(seed), `{}`, "shipping", route, 0, 3)
	if err != nil {
		return Verification{}, err
	}
	first, err := runtime.attempt(ctx, id, 0)
	if err != nil {
		return Verification{}, err
	}
	if err := runtime.sender.Close(); err != nil {
		return Verification{}, err
	}
	db, err := sqlitestore.Open(filepath.Join(runtime.dir, "sender.db"))
	if err != nil {
		return Verification{}, err
	}
	runtime.sender = db
	cooldown, err := sqlitestore.DestinationCooldown(ctx, db, "shipping")
	if err != nil {
		return Verification{}, err
	}
	if _, err := sqlitestore.ReplayNow(ctx, db, id, 4); err != nil {
		return Verification{}, err
	}
	_, earlyErr := runtime.attempt(ctx, id, 4)
	before, _, _, err := sqlitestore.ReceiverCounts(ctx, runtime.receiver)
	if err != nil {
		return Verification{}, err
	}
	snapshot, err := runtime.attempt(ctx, id, 5)
	if err != nil {
		return Verification{}, err
	}
	requests, receipts, shipments, err := sqlitestore.ReceiverCounts(ctx, runtime.receiver)
	if err != nil {
		return Verification{}, err
	}
	assertions := []Assertion{
		assert("first attempt received HTTP 429", 1, boolInt(first.LastError == "HTTP 429")),
		assert("cooldown persisted", 5, int(cooldown)),
		assert("early claim blocked", 1, boolInt(errors.Is(earlyErr, delivery.ErrNoEligibleDelivery))),
		assert("requests before cooldown expiry", 1, before),
		assert("eligible claim delivered", 1, boolInt(snapshot.Status == delivery.Delivered)),
		assert("receiver request count", 2, requests),
		assert("one shipment", 1, shipments),
	}
	result := previewResult("rate-limit", seed, []delivery.Snapshot{snapshot}, assertions)
	result.Requests, result.Receipts, result.Shipments = requests, receipts, shipments
	return result, nil
}

func verifyPartialFanout(ctx context.Context, seed int64) (Verification, error) {
	db, cleanup, err := previewDB()
	if err != nil {
		return Verification{}, err
	}
	defer cleanup()
	ids, err := sqlitestore.PublishMany(ctx, db, eventID(seed), `{}`, []sqlitestore.Destination{
		{ID: "shipping", Route: "fixture://shipping"},
		{ID: "inventory", Route: "fixture://inventory"},
	}, 0, 3)
	if err != nil {
		return Verification{}, err
	}
	shipping, inventory := ids[0], ids[1]
	shippingClaim, err := sqlitestore.ClaimDelivery(ctx, db, shipping, "worker-a", 0, 5)
	if err != nil {
		return Verification{}, err
	}
	if err := sqlitestore.Complete(ctx, db, shippingClaim, 0, 503, nil); err != nil {
		return Verification{}, err
	}
	inventoryClaim, err := sqlitestore.ClaimDelivery(ctx, db, inventory, "worker-b", 0, 5)
	if err != nil {
		return Verification{}, err
	}
	if err := sqlitestore.Complete(ctx, db, inventoryClaim, 0, 204, nil); err != nil {
		return Verification{}, err
	}
	replayed, err := sqlitestore.ReplayNow(ctx, db, shipping, 1)
	if err != nil {
		return Verification{}, err
	}
	shippingClaim, err = sqlitestore.ClaimDelivery(ctx, db, shipping, "worker-a", 1, 5)
	if err != nil {
		return Verification{}, err
	}
	if err := sqlitestore.Complete(ctx, db, shippingClaim, 1, 204, nil); err != nil {
		return Verification{}, err
	}
	shippingSnapshot, err := sqlitestore.GetSnapshot(ctx, db, shipping)
	if err != nil {
		return Verification{}, err
	}
	inventorySnapshot, err := sqlitestore.GetSnapshot(ctx, db, inventory)
	if err != nil {
		return Verification{}, err
	}
	assertions := []Assertion{
		assert("targeted replay accepted", 1, boolInt(replayed)),
		assert("shipping attempts", 2, shippingSnapshot.Attempts),
		assert("inventory attempts", 1, inventorySnapshot.Attempts),
		assert("both destinations delivered", 2, boolInt(shippingSnapshot.Status == delivery.Delivered)+boolInt(inventorySnapshot.Status == delivery.Delivered)),
	}
	return previewResult("partial-fanout", seed, []delivery.Snapshot{shippingSnapshot, inventorySnapshot}, assertions), nil
}

func previewDB() (*sql.DB, func(), error) {
	dir, err := os.MkdirTemp("", "hookshift-preview-")
	if err != nil {
		return nil, nil, err
	}
	db, err := sqlitestore.Open(filepath.Join(dir, "sender.db"))
	if err != nil {
		os.RemoveAll(dir)
		return nil, nil, err
	}
	cleanup := func() {
		db.Close()
		os.RemoveAll(dir)
	}
	return db, cleanup, nil
}

func previewResult(incident string, seed int64, snapshots []delivery.Snapshot, assertions []Assertion) Verification {
	result := Verification{SchemaVersion: SchemaVersion, Scenario: incident, Path: "canonical", Seed: seed,
		Deliveries: snapshots, Assertions: assertions, Passed: true}
	for _, assertion := range assertions {
		result.Passed = result.Passed && assertion.Passed
	}
	return result
}

func eventID(seed int64) string {
	return fmt.Sprintf("event-%d", seed)
}

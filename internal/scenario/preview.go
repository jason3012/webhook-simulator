package scenario

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jason3012/webhook-simulator/internal/delivery"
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
	dir, err := os.MkdirTemp("", "hookshift-rate-limit-")
	if err != nil {
		return Verification{}, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "sender.db")
	db, err := sqlitestore.Open(path)
	if err != nil {
		return Verification{}, err
	}
	id, err := sqlitestore.Publish(ctx, db, eventID(seed), `{}`, "shipping", "fixture://shipping", 0, 3)
	if err != nil {
		db.Close()
		return Verification{}, err
	}
	first, err := sqlitestore.ClaimDelivery(ctx, db, id, "worker", 0, 5)
	if err == nil {
		err = sqlitestore.Complete(ctx, db, first, 0, 429, nil)
	}
	if err == nil {
		err = sqlitestore.ConfigureDestination(ctx, db, "shipping", 1, false, 5)
	}
	if closeErr := db.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return Verification{}, err
	}
	db, err = sqlitestore.Open(path)
	if err != nil {
		return Verification{}, err
	}
	defer db.Close()
	cooldown, err := sqlitestore.DestinationCooldown(ctx, db, "shipping")
	if err != nil {
		return Verification{}, err
	}
	_, earlyErr := sqlitestore.ClaimDelivery(ctx, db, id, "worker", 4, 5)
	second, err := sqlitestore.ClaimDelivery(ctx, db, id, "worker", 5, 5)
	if err != nil {
		return Verification{}, err
	}
	if err := sqlitestore.Complete(ctx, db, second, 5, 204, nil); err != nil {
		return Verification{}, err
	}
	snapshot, err := sqlitestore.GetSnapshot(ctx, db, id)
	if err != nil {
		return Verification{}, err
	}
	assertions := []Assertion{
		assert("cooldown persisted", 5, int(cooldown)),
		assert("early claim blocked", 1, boolInt(errors.Is(earlyErr, delivery.ErrNoEligibleDelivery))),
		assert("eligible claim delivered", 1, boolInt(snapshot.Status == delivery.Delivered)),
	}
	return previewResult("rate-limit", seed, []delivery.Snapshot{snapshot}, assertions), nil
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

package sqlitestore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/jason3012/webhook-simulator/internal/delivery"
)

func TestPublishIsIdempotentAndRejectsConflict(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "sender.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	first, err := Publish(ctx, db, "event-1", `{"order":1}`, "shipping", "http://fixture", 0, 3)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Publish(ctx, db, "event-1", `{"order":1}`, "shipping", "http://fixture", 0, 3)
	if err != nil || second != first {
		t.Fatalf("second publish = %q, %v; want %q", second, err, first)
	}
	_, err = Publish(ctx, db, "event-1", `{"order":2}`, "shipping", "http://fixture", 0, 3)
	if !errors.Is(err, ErrEventConflict) {
		t.Fatalf("conflicting publish error = %v", err)
	}
}

func TestFiniteRetryAndCompletion(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "sender.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	id, err := Publish(ctx, db, "event-1", `{}`, "shipping", "http://fixture", 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	first, err := ClaimDelivery(ctx, db, id, "worker", 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if err := Complete(ctx, db, first, 0, 0, errors.New("lost response")); err != nil {
		t.Fatal(err)
	}
	second, err := ClaimDelivery(ctx, db, id, "worker", 1, 5)
	if err != nil {
		t.Fatal(err)
	}
	if err := Complete(ctx, db, second, 1, 204, nil); err != nil {
		t.Fatal(err)
	}
	snapshot, err := GetSnapshot(ctx, db, id)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Status != delivery.Delivered || snapshot.Attempts != 2 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
}

func TestRetryBudgetTerminates(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "sender.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	id, err := Publish(ctx, db, "event-1", `{}`, "shipping", "http://fixture", 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := ClaimDelivery(ctx, db, id, "worker", 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if err := Complete(ctx, db, claim, 0, 503, nil); err != nil {
		t.Fatal(err)
	}
	snapshot, err := GetSnapshot(ctx, db, id)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Status != delivery.Terminal {
		t.Fatalf("status = %s, want terminal", snapshot.Status)
	}
}

func TestPublishManyIsAtomic(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "sender.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	ids, err := PublishMany(ctx, db, "event-1", `{}`, []Destination{
		{ID: "shipping", Route: "fixture://shipping"},
		{ID: "inventory", Route: "fixture://inventory"},
	}, 0, 3)
	if err != nil || len(ids) != 2 {
		t.Fatalf("ids = %v, err = %v", ids, err)
	}
	for _, id := range ids {
		if _, err := GetSnapshot(ctx, db, id); err != nil {
			t.Fatalf("delivery %s missing: %v", id, err)
		}
	}
}

func TestDestinationCapacityAndReplayCoalescing(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "sender.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	firstID, err := Publish(ctx, db, "event-1", `{}`, "shipping", "fixture://shipping", 0, 3)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Publish(ctx, db, "event-2", `{}`, "shipping", "fixture://shipping", 0, 3)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := ClaimDelivery(ctx, db, firstID, "worker-a", 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if replayed, err := ReplayNow(ctx, db, firstID, 0); err != nil || replayed {
		t.Fatalf("inflight replay = %v, %v; want coalesced", replayed, err)
	}
	if _, err := ClaimNext(ctx, db, "worker-b", 0, 5); !errors.Is(err, delivery.ErrNoEligibleDelivery) {
		t.Fatalf("capacity claim error = %v", err)
	}
	if err := Complete(ctx, db, claim, 0, 204, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ClaimNext(ctx, db, "worker-b", 0, 5); err != nil {
		t.Fatal(err)
	}
}

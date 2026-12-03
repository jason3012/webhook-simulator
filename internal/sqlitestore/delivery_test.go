package sqlitestore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/jason3012/webhook-simulator/internal/delivery"
)

func TestExpiredFinalAttemptIsTerminalAndAudited(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "state with spaces #1.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	id, err := Publish(ctx, db, "event", "{}", "shipping", "fixture://shipping", 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := ClaimDelivery(ctx, db, id, "worker", 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if recovered, err := RecoverExpired(ctx, db, 6); err != nil || recovered != 1 {
		t.Fatalf("recovered = %d, error = %v", recovered, err)
	}
	snapshot, err := GetSnapshot(ctx, db, id)
	if err != nil || snapshot.Status != delivery.Terminal {
		t.Fatalf("snapshot = %+v, error = %v", snapshot, err)
	}
	var disposition string
	if err := db.QueryRowContext(ctx, "SELECT disposition FROM attempts WHERE delivery_id = ?", id).Scan(&disposition); err != nil || disposition != "unknown" {
		t.Fatalf("disposition = %q, error = %v", disposition, err)
	}
	if err := Complete(ctx, db, claim, 6, 204, nil); err == nil {
		t.Fatal("completion from expired worker was accepted")
	}
}

func TestCompetingClaimsAcrossConnections(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sender.db")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	id, err := Publish(ctx, first, "event", "{}", "shipping", "fixture://shipping", 0, 3)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	go func() {
		<-start
		_, err := ClaimDelivery(ctx, first, id, "first", 0, 5)
		results <- err
	}()
	go func() {
		<-start
		_, err := ClaimDelivery(ctx, second, id, "second", 0, 5)
		results <- err
	}()
	close(start)
	a, b := <-results, <-results
	if !((a == nil && errors.Is(b, delivery.ErrNoEligibleDelivery)) ||
		(b == nil && errors.Is(a, delivery.ErrNoEligibleDelivery))) {
		t.Fatalf("claims returned %v and %v", a, b)
	}
}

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

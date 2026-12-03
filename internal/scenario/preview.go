package scenario

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sync/atomic"

	"github.com/jason3012/webhook-simulator/internal/delivery"
	"github.com/jason3012/webhook-simulator/internal/fixture"
	"github.com/jason3012/webhook-simulator/internal/sqlitestore"
)

func VerifyPreview(ctx context.Context, incident string, seed int64) (Verification, error) {
	switch incident {
	case "stale-worker":
		return verifyStaleWorker(ctx, seed, false)
	case "rate-limit":
		return verifyRateLimit(ctx, seed, false)
	case "partial-fanout":
		return verifyPartialFanout(ctx, seed, false)
	default:
		return Verification{}, errors.New("unknown preview incident")
	}
}

func verifyStaleWorker(ctx context.Context, seed int64, losing bool) (Verification, error) {
	var first atomic.Bool
	runtime, err := startRouteIncident(func(*http.Request) int {
		if !first.Swap(true) {
			return http.StatusServiceUnavailable
		}
		return http.StatusNoContent
	})
	if err != nil {
		return Verification{}, err
	}
	defer runtime.close()
	db := runtime.sender
	id, err := sqlitestore.Publish(ctx, db, eventID(seed), `{}`, "shipping", runtime.route("/shipping"), 0, 3)
	if err != nil {
		return Verification{}, err
	}
	workerA, err := sqlitestore.ClaimDelivery(ctx, db, id, "worker-a", 0, 5)
	if err != nil {
		return Verification{}, err
	}
	status, sendErr := runtime.client.Send(ctx, workerA.Route, workerA.DeliveryID, workerA.Payload)
	losing, err = runtime.decide(ctx, losing)
	if err != nil {
		return Verification{}, err
	}
	if losing {
		if err := sqlitestore.Complete(ctx, db, workerA, 0, status, sendErr); err != nil {
			return Verification{}, err
		}
		snapshot, err := sqlitestore.GetSnapshot(ctx, db, id)
		if err != nil {
			return Verification{}, err
		}
		return runtime.verifyReceiver(ctx, "stale-worker", seed, true, []delivery.Snapshot{snapshot}, 2, 1)
	}
	recovered, err := sqlitestore.RecoverExpired(ctx, db, 6)
	if err != nil {
		return Verification{}, err
	}
	workerB, err := sqlitestore.ClaimDelivery(ctx, db, id, "worker-b", 6, 5)
	if err != nil {
		return Verification{}, err
	}
	if _, err := runtime.sendClaim(ctx, workerB, 6); err != nil {
		return Verification{}, err
	}
	staleErr := sqlitestore.Complete(ctx, db, workerA, 6, status, sendErr)
	snapshot, err := sqlitestore.GetSnapshot(ctx, db, id)
	if err != nil {
		return Verification{}, err
	}
	assertions := []Assertion{
		assert("expired claims recovered", 1, int(recovered)),
		assert("stale completion rejected", 1, boolInt(staleErr != nil)),
		assert("new owner success preserved", 1, boolInt(snapshot.Status == delivery.Delivered)),
		assert("attempt history", 2, snapshot.Attempts),
		assert("original worker received HTTP 503", 503, status),
	}
	return runtime.verifyReceiver(ctx, "stale-worker", seed, false, []delivery.Snapshot{snapshot}, 2, 1, assertions...)
}

func verifyRateLimit(ctx context.Context, seed int64, losing bool) (Verification, error) {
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
	losing, err = runtime.decide(ctx, losing)
	if err != nil {
		return Verification{}, err
	}
	if losing {
		return runtime.verifyReceiver(ctx, "rate-limit", seed, true, []delivery.Snapshot{first}, 2, 1,
			assert("first attempt received HTTP 429", 1, boolInt(first.LastError == "HTTP 429")))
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
	err = runtime.addEvidence(ctx, &result)
	return result, err
}

func verifyPartialFanout(ctx context.Context, seed int64, losing bool) (Verification, error) {
	var failed atomic.Bool
	runtime, err := startRouteIncident(func(r *http.Request) int {
		if r.URL.Path == "/shipping" && !failed.Swap(true) {
			return http.StatusServiceUnavailable
		}
		return http.StatusNoContent
	})
	if err != nil {
		return Verification{}, err
	}
	defer runtime.close()
	db := runtime.sender
	ids, err := sqlitestore.PublishMany(ctx, db, eventID(seed), `{}`, []sqlitestore.Destination{
		{ID: "shipping", Route: runtime.route("/shipping")},
		{ID: "inventory", Route: runtime.route("/inventory")},
	}, 0, 3)
	if err != nil {
		return Verification{}, err
	}
	shipping, inventory := ids[0], ids[1]
	shippingSnapshot, err := runtime.attempt(ctx, shipping, 0)
	if err != nil {
		return Verification{}, err
	}
	inventorySnapshot, err := runtime.attempt(ctx, inventory, 0)
	if err != nil {
		return Verification{}, err
	}
	firstStatus := shippingSnapshot.LastError
	losing, err = runtime.decide(ctx, losing)
	if err != nil {
		return Verification{}, err
	}
	if !losing {
		replayed, err := sqlitestore.ReplayNow(ctx, db, shipping, 1)
		if err != nil {
			return Verification{}, err
		}
		if !replayed {
			return Verification{}, errors.New("shipping replay was ineligible")
		}
		shippingSnapshot, err = runtime.attempt(ctx, shipping, 1)
		if err != nil {
			return Verification{}, err
		}
	}
	var inventoryRequests int
	if err := runtime.receiver.QueryRowContext(ctx, "SELECT COUNT(*) FROM request_journal WHERE delivery_id = ?", inventory).Scan(&inventoryRequests); err != nil {
		return Verification{}, err
	}
	return runtime.verifyReceiver(ctx, "partial-fanout", seed, losing, []delivery.Snapshot{shippingSnapshot, inventorySnapshot}, 3, 2,
		assert("Shipping reported an outage", 1, boolInt(firstStatus == "HTTP 503")),
		assert("shipping attempts", 2, shippingSnapshot.Attempts),
		assert("Inventory HTTP requests", 1, inventoryRequests),
		assert("both destinations delivered", 2, boolInt(shippingSnapshot.Status == delivery.Delivered)+boolInt(inventorySnapshot.Status == delivery.Delivered)))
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

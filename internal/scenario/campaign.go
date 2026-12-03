package scenario

import (
	"context"
	"fmt"
	"net"
	"net/http"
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
		if path == "connection-refused" {
			return campaignConnectionRefused(ctx, seed)
		}
		return campaignOffline(ctx, seed, path == "losing")
	case "broken-destination":
		return campaignBrokenRoute(ctx, seed, path == "losing")
	case "partial-fanout":
		return verifyPartialFanout(ctx, seed, path == "losing")
	case "stale-worker":
		return verifyStaleWorker(ctx, seed, path == "losing")
	case "rate-limit":
		return verifyRateLimit(ctx, seed, path == "losing")
	case "worker-crash", "replay-race",
		"slow-destination", "poisonous-event", "ordered-state", "retry-storm":
		return verifyCampaignState(ctx, incident, seed, path == "losing")
	default:
		return Verification{}, fmt.Errorf("unknown campaign incident %q", incident)
	}
}

func campaignConnectionRefused(ctx context.Context, seed int64) (Verification, error) {
	runtime, err := startRun("", false)
	if err != nil {
		return Verification{}, err
	}
	defer runtime.close()
	reservation, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return Verification{}, err
	}
	address := reservation.Addr().String()
	if err := reservation.Close(); err != nil {
		return Verification{}, err
	}
	id, err := sqlitestore.Publish(ctx, runtime.sender, eventID(seed), `{}`, "shipping", "http://"+address+"/shipping", 0, 3)
	if err != nil {
		return Verification{}, err
	}
	failed, err := runtime.attempt(ctx, id, 0)
	if err != nil {
		return Verification{}, err
	}
	var transportFailure int
	err = runtime.sender.QueryRowContext(ctx, "SELECT COUNT(*) FROM attempts WHERE delivery_id = ? AND http_status IS NULL AND disposition = 'retryable'", id).Scan(&transportFailure)
	if err != nil {
		return Verification{}, err
	}
	restored, err := net.Listen("tcp4", address)
	if err != nil {
		return Verification{}, err
	}
	defer restored.Close()
	go runtime.server.Serve(restored)
	snapshot, err := runtime.attempt(ctx, id, 1)
	if err != nil {
		return Verification{}, err
	}
	result, err := runtime.verifyReceiver(ctx, "receiver-offline", seed, false, []delivery.Snapshot{snapshot}, 1, 1,
		assert("transport attempt failed without HTTP response", 1, transportFailure),
		assert("original delivery waited and then shipped", 1, boolInt(failed.Status == delivery.RetryWait && snapshot.Status == delivery.Delivered)))
	result.Path = "connection-refused"
	return result, err
}

func verifyCampaignState(ctx context.Context, incident string, seed int64, losing bool) (Verification, error) {
	runtime, err := startCampaignReceiver(incident)
	if err != nil {
		return Verification{}, err
	}
	defer runtime.close()
	var snapshots []delivery.Snapshot
	var assertions []Assertion
	switch incident {
	case "worker-crash":
		snapshots, assertions, err = campaignWorkerCrash(ctx, runtime, seed, losing)
	case "replay-race":
		snapshots, assertions, err = campaignReplayRace(ctx, runtime, seed, losing)
	case "slow-destination":
		snapshots, assertions, err = campaignSlowDestination(ctx, runtime, seed, losing)
	case "poisonous-event":
		snapshots, assertions, err = campaignPoison(ctx, runtime, seed, losing)
	case "ordered-state":
		snapshots, assertions, err = campaignOrdered(ctx, runtime, seed, losing)
	case "retry-storm":
		snapshots, assertions, err = campaignStorm(ctx, runtime, seed, losing)
	}
	if err != nil {
		return Verification{}, err
	}
	expected := map[string][2]int{
		"worker-crash": {1, 1}, "replay-race": {1, 1}, "slow-destination": {2, 2},
		"poisonous-event": {2, 1}, "ordered-state": {3, 2}, "retry-storm": {11, 6},
	}
	counts := expected[incident]
	return runtime.verifyReceiver(ctx, incident, seed, losing, snapshots, counts[0], counts[1], assertions...)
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
	id, err := sqlitestore.Publish(ctx, db, eventID(seed), `{}`, "shipping", runtime.route("/shipping"), 0, 3)
	if err != nil {
		return Verification{}, err
	}
	for _, tick := range []int64{0, 1} {
		if _, err := runtime.attempt(ctx, id, tick); err != nil {
			return Verification{}, err
		}
	}
	losing, err = runtime.decide(ctx, losing)
	if err != nil {
		return Verification{}, err
	}
	restored.Store(!losing)
	if _, err := runtime.attempt(ctx, id, 3); err != nil {
		return Verification{}, err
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
	losing, err = runtime.decide(ctx, losing)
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

func campaignWorkerCrash(ctx context.Context, runtime *run, seed int64, losing bool) ([]delivery.Snapshot, []Assertion, error) {
	db := runtime.sender
	id, err := sqlitestore.Publish(ctx, db, eventID(seed), `{}`, "shipping", runtime.route("/shipping"), 0, 3)
	if err != nil {
		return nil, nil, err
	}
	if _, err := sqlitestore.ClaimDelivery(ctx, db, id, "worker-a", 0, 5); err != nil {
		return nil, nil, err
	}
	losing, err = runtime.decide(ctx, losing)
	if err != nil {
		return nil, nil, err
	}
	if !losing {
		if _, err := sqlitestore.RecoverExpired(ctx, db, 6); err != nil {
			return nil, nil, err
		}
		if _, err := runtime.attempt(ctx, id, 6); err != nil {
			return nil, nil, err
		}
	}
	snapshot, err := sqlitestore.GetSnapshot(ctx, db, id)
	return []delivery.Snapshot{snapshot}, []Assertion{assert("replacement delivered persisted claim", 1, boolInt(snapshot.Status == delivery.Delivered))}, err
}

func campaignReplayRace(ctx context.Context, runtime *run, seed int64, losing bool) ([]delivery.Snapshot, []Assertion, error) {
	db := runtime.sender
	id, err := sqlitestore.Publish(ctx, db, eventID(seed), `{}`, "shipping", runtime.route("/shipping"), 5, 3)
	if err != nil {
		return nil, nil, err
	}
	losing, err = runtime.decide(ctx, losing)
	if err != nil {
		return nil, nil, err
	}
	for range 2 {
		if _, err := sqlitestore.ReplayNow(ctx, db, id, 0); err != nil {
			return nil, nil, err
		}
	}
	if _, err := runtime.attempt(ctx, id, 0); err != nil {
		return nil, nil, err
	}
	if losing {
		fresh, err := sqlitestore.Publish(ctx, db, eventID(seed)+"-fresh", `{}`, "shipping", runtime.route("/shipping"), 0, 3)
		if err != nil {
			return nil, nil, err
		}
		if _, err := runtime.attempt(ctx, fresh, 0); err != nil {
			return nil, nil, err
		}
	}
	snapshots, err := sqlitestore.ListSnapshots(ctx, db)
	return snapshots, []Assertion{assert("one logical delivery", 1, len(snapshots)), assert("one reserved attempt", 1, snapshots[0].Attempts)}, err
}

func campaignSlowDestination(ctx context.Context, runtime *run, seed int64, losing bool) ([]delivery.Snapshot, []Assertion, error) {
	db := runtime.sender
	shipping, err := sqlitestore.Publish(ctx, db, eventID(seed)+"-shipping", `{}`, "shipping", runtime.route("/shipping"), 0, 3)
	if err != nil {
		return nil, nil, err
	}
	inventory, err := sqlitestore.Publish(ctx, db, eventID(seed)+"-inventory", `{}`, "inventory", runtime.route("/inventory"), 0, 3)
	if err != nil {
		return nil, nil, err
	}
	shippingClaim, err := sqlitestore.ClaimDelivery(ctx, db, shipping, "worker-a", 0, 10)
	if err != nil {
		return nil, nil, err
	}
	losing, err = runtime.decide(ctx, losing)
	if err != nil {
		return nil, nil, err
	}
	healthyID := inventory
	if losing {
		healthyID = ""
	}
	if err := runtime.runWhileShippingBlocked(ctx, shippingClaim, healthyID); err != nil {
		return nil, nil, err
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

func campaignPoison(ctx context.Context, runtime *run, seed int64, losing bool) ([]delivery.Snapshot, []Assertion, error) {
	db := runtime.sender
	original, err := sqlitestore.Publish(ctx, db, eventID(seed), `{"schema":0}`, "shipping", runtime.route("/shipping"), 0, 3)
	if err != nil {
		return nil, nil, err
	}
	if _, err := runtime.attempt(ctx, original, 0); err != nil {
		return nil, nil, err
	}
	if _, err := sqlitestore.Quarantine(ctx, db, original, "unsupported schema"); err != nil {
		return nil, nil, err
	}
	losing, err = runtime.decide(ctx, losing)
	if err != nil {
		return nil, nil, err
	}
	if !losing {
		corrected, err := sqlitestore.Publish(ctx, db, eventID(seed)+"-corrected", `{"schema":1}`, "shipping", runtime.route("/shipping"), 1, 3)
		if err != nil {
			return nil, nil, err
		}
		if _, err := runtime.attempt(ctx, corrected, 1); err != nil {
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

func campaignOrdered(ctx context.Context, runtime *run, seed int64, losing bool) ([]delivery.Snapshot, []Assertion, error) {
	db := runtime.sender
	v2, err := sqlitestore.Publish(ctx, db, eventID(seed)+"-v2", `{"version":2}`, "inventory", runtime.route("/inventory"), 0, 3)
	if err != nil {
		return nil, nil, err
	}
	if _, err := runtime.attempt(ctx, v2, 0); err != nil {
		return nil, nil, err
	}
	losing, err = runtime.decide(ctx, losing)
	if err != nil {
		return nil, nil, err
	}
	if !losing {
		v1, err := sqlitestore.Publish(ctx, db, eventID(seed)+"-v1", `{"version":1}`, "inventory", runtime.route("/inventory"), 1, 3)
		if err != nil {
			return nil, nil, err
		}
		if _, err := runtime.attempt(ctx, v1, 1); err != nil {
			return nil, nil, err
		}
		if _, err := sqlitestore.ReopenTerminal(ctx, db, v2, 2); err != nil {
			return nil, nil, err
		}
		if _, err := runtime.attempt(ctx, v2, 2); err != nil {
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

func campaignStorm(ctx context.Context, runtime *run, seed int64, losing bool) ([]delivery.Snapshot, []Assertion, error) {
	db := runtime.sender
	var shippingIDs []string
	for i := range 5 {
		id, err := sqlitestore.Publish(ctx, db, fmt.Sprintf("%s-%d", eventID(seed), i), `{}`, "shipping", runtime.route("/shipping"), 0, 3)
		if err != nil {
			return nil, nil, err
		}
		shippingIDs = append(shippingIDs, id)
		if _, err := runtime.attempt(ctx, id, 0); err != nil {
			return nil, nil, err
		}
	}
	inventory, err := sqlitestore.Publish(ctx, db, eventID(seed)+"-inventory", `{}`, "inventory", runtime.route("/inventory"), 1, 3)
	if err != nil {
		return nil, nil, err
	}
	losing, err = runtime.decide(ctx, losing)
	if err != nil {
		return nil, nil, err
	}
	if !losing {
		if _, err := runtime.attempt(ctx, inventory, 1); err != nil {
			return nil, nil, err
		}
	}
	for _, id := range shippingIDs {
		if _, err := runtime.attempt(ctx, id, 1); err != nil {
			return nil, nil, err
		}
	}
	snapshots, err := sqlitestore.ListSnapshots(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	var firstEffect string
	if err := runtime.receiver.QueryRowContext(ctx, "SELECT delivery_id FROM shipments ORDER BY rowid LIMIT 1").Scan(&firstEffect); err != nil {
		return nil, nil, err
	}
	return snapshots, []Assertion{assert("healthy destination shipped first", 1, boolInt(firstEffect == inventory))}, nil
}

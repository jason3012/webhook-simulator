package scenario

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/jason3012/webhook-simulator/internal/delivery"
	"github.com/jason3012/webhook-simulator/internal/fixture"
	"github.com/jason3012/webhook-simulator/internal/sqlitestore"
)

func startRouteIncident(status func(*http.Request) int) (*run, error) {
	return startRunWithReceiver("", func(db *sql.DB) http.Handler {
		healthy := fixture.NewScenarioReceiver(db).Handler(false)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			code := status(r)
			if code == http.StatusNoContent {
				healthy.ServeHTTP(w, r)
				return
			}
			if err := sqlitestore.JournalRejectedRequest(r.Context(), db, r.Header.Get("Webhook-Delivery-ID")); err != nil {
				http.Error(w, "journal unavailable", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(code)
		})
	})
}

func (runtime *run) route(path string) string {
	return "http://" + runtime.listener.Addr().String() + path
}

func (runtime *run) verifyReceiver(ctx context.Context, incident string, seed int64, losing bool, snapshots []delivery.Snapshot, expectedRequests, expectedEffects int, assertions ...Assertion) (Verification, error) {
	requests, receipts, shipments, err := sqlitestore.ReceiverCounts(ctx, runtime.receiver)
	if err != nil {
		return Verification{}, err
	}
	assertions = append(assertions,
		assert("HTTP requests", expectedRequests, requests),
		assert("receiver receipts", expectedEffects, receipts),
		assert("shipment effects", expectedEffects, shipments))
	result := previewResult(incident, seed, snapshots, assertions)
	result.Requests, result.Receipts, result.Shipments = requests, receipts, shipments
	if losing {
		result.Path = "losing"
	}
	return result, nil
}

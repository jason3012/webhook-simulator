package scenario

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jason3012/webhook-simulator/internal/delivery"
	"github.com/jason3012/webhook-simulator/internal/fixture"
	"github.com/jason3012/webhook-simulator/internal/sqlitestore"
)

type shippingBarrier struct {
	arrived chan struct{}
	release chan struct{}
}

func startCampaignReceiver(incident string) (*run, error) {
	barrier := shippingBarrier{arrived: make(chan struct{}), release: make(chan struct{})}
	var rejected atomic.Int32
	var versionMu sync.Mutex
	runtime, err := startRunWithReceiver("", func(db *sql.DB) http.Handler {
		healthy := fixture.NewScenarioReceiver(db).Handler(false)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			status := http.StatusNoContent
			switch incident {
			case "slow-destination":
				if r.URL.Path == "/shipping" {
					close(barrier.arrived)
					select {
					case <-barrier.release:
					case <-r.Context().Done():
						return
					}
				}
			case "retry-storm":
				if r.URL.Path == "/shipping" && rejected.Add(1) <= 5 {
					status = http.StatusServiceUnavailable
				}
			case "poisonous-event", "ordered-state":
				body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
				var payload struct{ Schema, Version int }
				if err != nil || json.Unmarshal(body, &payload) != nil {
					status = http.StatusBadRequest
					break
				}
				r.Body = io.NopCloser(bytes.NewReader(body))
				if incident == "poisonous-event" && payload.Schema != 1 {
					status = http.StatusUnprocessableEntity
				}
				if incident == "ordered-state" {
					versionMu.Lock()
					defer versionMu.Unlock()
					var applied int
					if err := db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM shipments").Scan(&applied); err != nil {
						status = http.StatusInternalServerError
					} else if payload.Version != applied+1 {
						status = http.StatusConflict
					}
				}
			}
			if status == http.StatusNoContent {
				healthy.ServeHTTP(w, r)
				return
			}
			if err := sqlitestore.JournalRejectedRequest(r.Context(), db, r.Header.Get("Webhook-Delivery-ID")); err != nil {
				http.Error(w, "journal unavailable", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(status)
		})
	})
	if err == nil {
		runtime.shipping = barrier
	}
	return runtime, err
}

func (runtime *run) runWhileShippingBlocked(ctx context.Context, shipping delivery.Claim, inventory string) error {
	wait, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := runtime.sendClaim(wait, shipping, 4)
		result <- err
	}()
	var err error
	select {
	case <-runtime.shipping.arrived:
		if inventory != "" {
			var snapshot delivery.Snapshot
			snapshot, err = runtime.attempt(wait, inventory, 0)
			if err == nil && snapshot.Status != delivery.Delivered {
				err = errors.New("inventory was not delivered while shipping was blocked")
			}
		}
	case <-wait.Done():
		err = wait.Err()
	}
	close(runtime.shipping.release)
	return errors.Join(err, <-result)
}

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
	err = runtime.addEvidence(ctx, &result)
	return result, err
}

func (runtime *run) addEvidence(ctx context.Context, result *Verification) error {
	rows, err := runtime.sender.QueryContext(ctx, "SELECT delivery_id, owner, claim_tick, disposition FROM attempts ORDER BY claim_tick, rowid")
	if err != nil {
		return err
	}
	for rows.Next() {
		var attempt AttemptEvidence
		if err := rows.Scan(&attempt.DeliveryID, &attempt.Worker, &attempt.Tick, &attempt.Outcome); err != nil {
			rows.Close()
			return err
		}
		result.Attempts = append(result.Attempts, attempt)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	arrivals, err := runtime.receiver.QueryContext(ctx, "SELECT delivery_id FROM request_journal ORDER BY sequence")
	if err != nil {
		return err
	}
	defer arrivals.Close()
	for arrivals.Next() {
		var id string
		if err := arrivals.Scan(&id); err != nil {
			return err
		}
		result.Arrivals = append(result.Arrivals, id)
	}
	return arrivals.Err()
}

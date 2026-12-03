package fixture

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"sync"

	"github.com/jason3012/webhook-simulator/internal/sqlitestore"
)

type ScenarioReceiver struct {
	db      *sql.DB
	mu      sync.Mutex
	aborted map[string]bool
}

func NewScenarioReceiver(db *sql.DB) *ScenarioReceiver {
	return &ScenarioReceiver{db: db, aborted: make(map[string]bool)}
}

func (receiver *ScenarioReceiver) Handler(dropFirstResponse bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil {
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}
		deliveryID := r.Header.Get("Webhook-Delivery-ID")
		if deliveryID == "" {
			http.Error(w, "missing delivery ID", http.StatusBadRequest)
			return
		}
		if err := receiver.commit(r.Context(), deliveryID, string(body)); err != nil {
			http.Error(w, "persist receipt", http.StatusInternalServerError)
			return
		}
		receiver.mu.Lock()
		abort := !receiver.aborted[deliveryID]
		receiver.aborted[deliveryID] = true
		receiver.mu.Unlock()
		if abort && dropFirstResponse {
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func (receiver *ScenarioReceiver) commit(ctx context.Context, deliveryID, body string) error {
	return sqlitestore.ApplyReceiverEffect(ctx, receiver.db, deliveryID, body)
}

func LostResponseHandler(db *sql.DB) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil {
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}
		if err := sqlitestore.RecordReceipt(r.Context(), db, r.Header.Get("Webhook-Delivery-ID"), string(body)); err != nil {
			http.Error(w, "persist receipt", http.StatusInternalServerError)
			return
		}
		panic(http.ErrAbortHandler)
	})
}

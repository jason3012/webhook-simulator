package fixture

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"sync"
	"time"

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

func (receiver *ScenarioReceiver) Handler() http.Handler {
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
		if abort {
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func (receiver *ScenarioReceiver) commit(ctx context.Context, deliveryID, body string) error {
	tx, err := receiver.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err = tx.ExecContext(ctx, `INSERT INTO request_journal(delivery_id, payload, received_at)
		VALUES(?, ?, ?)`, deliveryID, body, now); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO receiver_receipts(delivery_id, body, received_at)
		VALUES(?, ?, ?)`, deliveryID, body, now); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO shipments(delivery_id, payload, created_at)
		VALUES(?, ?, ?)`, deliveryID, body, now); err != nil {
		return err
	}
	return tx.Commit()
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

package fixture

import (
	"database/sql"
	"io"
	"net/http"

	"github.com/jason3012/webhook-simulator/internal/sqlitestore"
)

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

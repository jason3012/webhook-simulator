package spike

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/jason3012/webhook-simulator/internal/fixture"
	"github.com/jason3012/webhook-simulator/internal/sqlitestore"
)

type Result struct {
	Check          string `json:"check"`
	SQLiteVersion  string `json:"sqlite_version,omitempty"`
	Committed      int    `json:"committed"`
	TransportError bool   `json:"transport_error,omitempty"`
	Passed         bool   `json:"passed"`
}

func Write(ctx context.Context, dbPath, id string) error {
	db, err := sqlitestore.Open(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	return sqlitestore.WriteProbe(ctx, db, id)
}

func ConcurrentWriters(ctx context.Context, executable string) (Result, error) {
	dir, err := os.MkdirTemp("", "hookshift-writers-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(dir)
	dbPath := filepath.Join(dir, "spike.db")
	// Establish WAL and migrations before the processes race for write locks.
	// The acceptance target is competing process writers, not migration startup.
	db, err := sqlitestore.Open(dbPath)
	if err != nil {
		return Result{}, err
	}
	if err := db.Close(); err != nil {
		return Result{}, err
	}
	commands := []*exec.Cmd{
		exec.CommandContext(ctx, executable, "spike", "writer", "--db", dbPath, "--id", "writer-a"),
		exec.CommandContext(ctx, executable, "spike", "writer", "--db", dbPath, "--id", "writer-b"),
	}
	outputs := make([]bytes.Buffer, len(commands))
	for index, command := range commands {
		command.Stdout = &outputs[index]
		command.Stderr = &outputs[index]
		if err := command.Start(); err != nil {
			return Result{}, err
		}
	}
	for index, command := range commands {
		if err := command.Wait(); err != nil {
			return Result{}, fmt.Errorf("writer process: %w: %s", err, outputs[index].String())
		}
	}
	db, err = sqlitestore.Open(dbPath)
	if err != nil {
		return Result{}, err
	}
	defer db.Close()
	count, err := sqlitestore.CountProbeWrites(ctx, db)
	if err != nil {
		return Result{}, err
	}
	version, err := sqlitestore.SQLiteVersion(ctx, db)
	result := Result{Check: "concurrent-writers", SQLiteVersion: version, Committed: count, Passed: count == 2}
	if err != nil || !result.Passed {
		return result, errors.Join(err, fmt.Errorf("expected 2 committed writes, got %d", count))
	}
	return result, nil
}

func ResponseLoss(ctx context.Context) (Result, error) {
	dir, err := os.MkdirTemp("", "hookshift-response-loss-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(dir)
	db, err := sqlitestore.Open(filepath.Join(dir, "receiver.db"))
	if err != nil {
		return Result{}, err
	}
	defer db.Close()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return Result{}, err
	}
	server := &http.Server{Handler: fixture.LostResponseHandler(db), ReadHeaderTimeout: time.Second}
	serverError := make(chan error, 1)
	go func() { serverError <- server.Serve(listener) }()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
		<-serverError
	}()

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	client := &http.Client{
		Timeout:   2 * time.Second,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+listener.Addr().String(), bytes.NewBufferString(`{"order":"spike"}`))
	if err != nil {
		return Result{}, err
	}
	request.Header.Set("Webhook-Delivery-ID", "spike-delivery")
	response, requestErr := client.Do(request)
	if response != nil {
		response.Body.Close()
	}
	count, countErr := sqlitestore.CountReceipts(ctx, db)
	result := Result{Check: "response-loss", Committed: count, TransportError: requestErr != nil, Passed: count == 1 && requestErr != nil}
	if countErr != nil || !result.Passed {
		return result, errors.Join(countErr, fmt.Errorf("expected one receipt and a transport error"))
	}
	return result, nil
}

func PrintJSON(result Result) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(result)
}

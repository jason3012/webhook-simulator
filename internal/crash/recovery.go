package crash

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jason3012/webhook-simulator/internal/delivery"
	"github.com/jason3012/webhook-simulator/internal/sqlitestore"
	"github.com/jason3012/webhook-simulator/internal/transport"
)

type Result struct {
	Checkpoint string `json:"checkpoint"`
	Killed     bool   `json:"killed"`
	Recovered  bool   `json:"recovered"`
	Requests   int    `json:"requests"`
	Shipments  int    `json:"shipments"`
	Passed     bool   `json:"passed"`
}

func Run(ctx context.Context, executable, checkpoint string) (Result, error) {
	if checkpoint != "claim-before-send" && checkpoint != "effect-before-finalize" {
		return Result{}, fmt.Errorf("unknown checkpoint %q", checkpoint)
	}
	dir, err := os.MkdirTemp("", "hookshift-crash-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(dir)
	senderPath := filepath.Join(dir, "sender.db")
	receiverPath := filepath.Join(dir, "receiver.db")
	sender, err := sqlitestore.Open(senderPath)
	if err != nil {
		return Result{}, err
	}
	receiver, err := sqlitestore.Open(receiverPath)
	if err != nil {
		sender.Close()
		return Result{}, err
	}
	defer receiver.Close()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		sender.Close()
		return Result{}, err
	}
	defer listener.Close()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("Webhook-Delivery-ID")
		if r.Method != http.MethodPost || id == "" {
			http.Error(w, "expected a delivery", http.StatusBadRequest)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil {
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}
		if err := sqlitestore.ApplyReceiverEffect(r.Context(), receiver, id, string(body)); err != nil {
			http.Error(w, "persist receipt", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	server := &http.Server{Handler: handler, ReadTimeout: 2 * time.Second, WriteTimeout: 2 * time.Second}
	go server.Serve(listener)
	defer server.Close()
	deliveryID, err := sqlitestore.Publish(ctx, sender, "crash-event", `{}`, "shipping", "http://"+listener.Addr().String(), 0, 3)
	if err != nil {
		sender.Close()
		return Result{}, err
	}
	sender.Close()

	childCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	child := exec.CommandContext(childCtx, executable, "__worker", "--sender", senderPath,
		"--delivery", deliveryID, "--checkpoint", checkpoint)
	if output, err := startAndKill(child, checkpoint); err != nil {
		return Result{}, fmt.Errorf("crash worker: %w: %s", err, output)
	}
	sender, err = sqlitestore.Open(senderPath)
	if err != nil {
		return Result{}, err
	}
	defer sender.Close()
	before, _, _, err := sqlitestore.ReceiverCounts(ctx, receiver)
	if err != nil {
		return Result{}, err
	}
	recovered, err := sqlitestore.RecoverExpired(ctx, sender, 6)
	if err != nil {
		return Result{}, err
	}
	claim, err := sqlitestore.ClaimDelivery(ctx, sender, deliveryID, "replacement", 6, 5)
	if err != nil {
		return Result{}, err
	}
	status, err := send(ctx, claim)
	if err != nil {
		return Result{}, err
	}
	if err := sqlitestore.Complete(ctx, sender, claim, 6, status, nil); err != nil {
		return Result{}, err
	}
	snapshot, err := sqlitestore.GetSnapshot(ctx, sender, deliveryID)
	if err != nil {
		return Result{}, err
	}
	requests, _, shipments, err := sqlitestore.ReceiverCounts(ctx, receiver)
	if err != nil {
		return Result{}, err
	}
	expectedRequests := 1
	if checkpoint == "effect-before-finalize" {
		expectedRequests = 2
	}
	result := Result{Checkpoint: checkpoint, Killed: true, Recovered: recovered == 1,
		Requests: requests, Shipments: shipments}
	result.Passed = result.Recovered && snapshot.Status == delivery.Delivered &&
		before == expectedRequests-1 && requests == expectedRequests && shipments == 1
	return result, nil
}

func startAndKill(command *exec.Cmd, checkpoint string) (string, error) {
	var output bytes.Buffer
	command.Stderr = &output
	ready, err := command.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := command.Start(); err != nil {
		ready.Close()
		return "", err
	}
	scanner := bufio.NewScanner(ready)
	reached := scanner.Scan() && scanner.Text() == checkpoint
	killErr := command.Process.Kill()
	waitErr := command.Wait()
	if !reached {
		return output.String(), errors.New("worker did not reach " + checkpoint)
	}
	if killErr != nil {
		return output.String(), killErr
	}
	if waitErr == nil {
		return output.String(), errors.New("killed child exited successfully")
	}
	return output.String(), nil
}

func send(ctx context.Context, claim delivery.Claim) (int, error) {
	return transport.NewClient(2*time.Second).Send(ctx, claim.Route, claim.DeliveryID, claim.Payload)
}

func Child(ctx context.Context, senderPath, deliveryID, checkpoint string) error {
	if checkpoint != "claim-before-send" && checkpoint != "effect-before-finalize" {
		return fmt.Errorf("unknown checkpoint %q", checkpoint)
	}
	sender, err := sqlitestore.Open(senderPath)
	if err != nil {
		return err
	}
	defer sender.Close()
	claim, err := sqlitestore.ClaimDelivery(ctx, sender, deliveryID, "crash-worker", 0, 5)
	if err != nil {
		return err
	}
	if checkpoint == "effect-before-finalize" {
		status, err := send(ctx, claim)
		if err != nil {
			return err
		}
		if status != http.StatusNoContent {
			return fmt.Errorf("receiver did not confirm its commit: HTTP %d", status)
		}
	}
	if _, err := fmt.Fprintln(os.Stdout, checkpoint); err != nil {
		return err
	}
	waitCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-waitCtx.Done()
	return waitCtx.Err()
}

func Print(result Result) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(result)
}

package crash

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jason3012/webhook-simulator/internal/delivery"
	"github.com/jason3012/webhook-simulator/internal/sqlitestore"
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
	checkpointPath := filepath.Join(dir, "checkpoint")
	sender, err := sqlitestore.Open(senderPath)
	if err != nil {
		return Result{}, err
	}
	receiver, err := sqlitestore.Open(receiverPath)
	if err != nil {
		sender.Close()
		return Result{}, err
	}
	deliveryID, err := sqlitestore.Publish(ctx, sender, "crash-event", `{}`, "shipping", "fixture://shipping", 0, 3)
	if err != nil {
		sender.Close()
		receiver.Close()
		return Result{}, err
	}
	sender.Close()
	receiver.Close()

	child := exec.CommandContext(ctx, executable, "__worker", "--sender", senderPath, "--receiver", receiverPath,
		"--delivery", deliveryID, "--checkpoint", checkpoint, "--ready", checkpointPath)
	if output, err := startAndKill(child, checkpointPath); err != nil {
		return Result{}, fmt.Errorf("crash worker: %w: %s", err, output)
	}
	sender, err = sqlitestore.Open(senderPath)
	if err != nil {
		return Result{}, err
	}
	defer sender.Close()
	receiver, err = sqlitestore.Open(receiverPath)
	if err != nil {
		return Result{}, err
	}
	defer receiver.Close()
	recovered, err := sqlitestore.RecoverExpired(ctx, sender, 6)
	if err != nil {
		return Result{}, err
	}
	claim, err := sqlitestore.ClaimDelivery(ctx, sender, deliveryID, "replacement", 6, 5)
	if err != nil {
		return Result{}, err
	}
	if err := sqlitestore.ApplyReceiverEffect(ctx, receiver, deliveryID, claim.Payload); err != nil {
		return Result{}, err
	}
	if err := sqlitestore.Complete(ctx, sender, claim, 6, 204, nil); err != nil {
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
	result.Passed = result.Recovered && snapshot.Status == delivery.Delivered && requests == expectedRequests && shipments == 1
	return result, nil
}

func startAndKill(command *exec.Cmd, checkpointPath string) (string, error) {
	var output []byte
	if err := command.Start(); err != nil {
		return "", err
	}
	deadline := time.NewTimer(5 * time.Second)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer deadline.Stop()
	defer ticker.Stop()
	for {
		select {
		case <-deadline.C:
			_ = command.Process.Kill()
			_ = command.Wait()
			return string(output), errors.New("checkpoint timeout")
		case <-ticker.C:
			if _, err := os.Stat(checkpointPath); err == nil {
				if err := command.Process.Kill(); err != nil {
					return string(output), err
				}
				if err := command.Wait(); err == nil {
					return string(output), errors.New("killed child exited successfully")
				}
				return string(output), nil
			}
		}
	}
}

func Child(ctx context.Context, senderPath, receiverPath, deliveryID, checkpoint, readyPath string) error {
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
		receiver, err := sqlitestore.Open(receiverPath)
		if err != nil {
			return err
		}
		if err := sqlitestore.ApplyReceiverEffect(ctx, receiver, deliveryID, claim.Payload); err != nil {
			receiver.Close()
			return err
		}
		if err := receiver.Close(); err != nil {
			return err
		}
	}
	if err := os.WriteFile(readyPath, []byte(checkpoint), 0o600); err != nil {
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

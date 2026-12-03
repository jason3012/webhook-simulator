package sqlitestore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jason3012/webhook-simulator/internal/delivery"
)

var ErrEventConflict = errors.New("event ID already exists with different payload")

type Destination struct {
	ID    string
	Route string
}

func Publish(ctx context.Context, db *sql.DB, eventID, payload, destinationID, route string, tick int64, maxAttempts int) (string, error) {
	ids, err := PublishMany(ctx, db, eventID, payload, []Destination{{ID: destinationID, Route: route}}, tick, maxAttempts)
	if err != nil {
		return "", err
	}
	return ids[0], nil
}

func PublishMany(ctx context.Context, db *sql.DB, eventID, payload string, destinations []Destination, tick int64, maxAttempts int) ([]string, error) {
	if len(destinations) == 0 {
		return nil, fmt.Errorf("at least one destination is required")
	}
	hashBytes := sha256.Sum256([]byte(payload))
	payloadHash := hex.EncodeToString(hashBytes[:])
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var existingHash string
	err = tx.QueryRowContext(ctx, "SELECT payload_hash FROM events WHERE id = ?", eventID).Scan(&existingHash)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if _, err = tx.ExecContext(ctx, "INSERT INTO events(id, payload, payload_hash, created_tick) VALUES(?, ?, ?, ?)", eventID, payload, payloadHash, tick); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	case existingHash != payloadHash:
		return nil, ErrEventConflict
	}
	deliveryIDs := make([]string, 0, len(destinations))
	for _, destination := range destinations {
		deliveryID := delivery.StableID(eventID, destination.ID)
		if _, err = tx.ExecContext(ctx, `INSERT INTO destinations(id, route) VALUES(?, ?)
			ON CONFLICT(id) DO UPDATE SET route = excluded.route`, destination.ID, destination.Route); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO deliveries
			(id, event_id, destination_id, status, due_tick, max_attempts)
			VALUES(?, ?, ?, ?, ?, ?)`, deliveryID, eventID, destination.ID, delivery.Queued, tick, maxAttempts); err != nil {
			return nil, err
		}
		deliveryIDs = append(deliveryIDs, deliveryID)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return deliveryIDs, nil
}

func ClaimNext(ctx context.Context, db *sql.DB, owner string, tick, leaseTicks int64) (delivery.Claim, error) {
	return claim(ctx, db, owner, tick, leaseTicks, "")
}

func ClaimDelivery(ctx context.Context, db *sql.DB, deliveryID, owner string, tick, leaseTicks int64) (delivery.Claim, error) {
	return claim(ctx, db, owner, tick, leaseTicks, deliveryID)
}

func claim(ctx context.Context, db *sql.DB, owner string, tick, leaseTicks int64, deliveryID string) (delivery.Claim, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return delivery.Claim{}, err
	}
	defer tx.Rollback()
	var claim delivery.Claim
	err = tx.QueryRowContext(ctx, `SELECT d.id, d.event_id, d.destination_id, dst.route, e.payload,
		d.generation + 1,
		(SELECT COUNT(*) FROM attempts history WHERE history.delivery_id = d.id) + 1,
		d.attempts_in_epoch + 1
		FROM deliveries d
		JOIN events e ON e.id = d.event_id
		JOIN destinations dst ON dst.id = d.destination_id
		WHERE d.status IN (?, ?) AND d.due_tick <= ? AND dst.paused = 0
		AND dst.next_eligible_tick <= ?
		AND (SELECT COUNT(*) FROM deliveries active WHERE active.destination_id = d.destination_id
			AND active.status = ?) < dst.capacity
		AND d.attempts_in_epoch < d.max_attempts
		AND (? = '' OR d.id = ?)
		ORDER BY d.due_tick, d.id LIMIT 1`, delivery.Queued, delivery.RetryWait, tick, tick,
		delivery.Inflight, deliveryID, deliveryID).Scan(
		&claim.DeliveryID, &claim.EventID, &claim.Destination, &claim.Route, &claim.Payload,
		&claim.Generation, &claim.Attempt, &claim.EpochAttempt)
	if errors.Is(err, sql.ErrNoRows) {
		return delivery.Claim{}, delivery.ErrNoEligibleDelivery
	}
	if err != nil {
		return delivery.Claim{}, err
	}
	claim.Owner = owner
	claim.LeaseDeadline = tick + leaseTicks
	result, err := tx.ExecContext(ctx, `UPDATE deliveries SET status = ?, generation = ?, lease_owner = ?,
		lease_deadline = ?, attempts_in_epoch = ? WHERE id = ? AND status IN (?, ?)`,
		delivery.Inflight, claim.Generation, owner, claim.LeaseDeadline, claim.EpochAttempt, claim.DeliveryID,
		delivery.Queued, delivery.RetryWait)
	if err != nil {
		return delivery.Claim{}, err
	}
	if affected, _ := result.RowsAffected(); affected != 1 {
		return delivery.Claim{}, delivery.ErrNoEligibleDelivery
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO attempts
		(delivery_id, attempt_number, generation, owner, claim_tick)
		VALUES(?, ?, ?, ?, ?)`, claim.DeliveryID, claim.Attempt, claim.Generation, owner, tick); err != nil {
		return delivery.Claim{}, err
	}
	if err := tx.Commit(); err != nil {
		return delivery.Claim{}, err
	}
	return claim, nil
}

func ConfigureDestination(ctx context.Context, db *sql.DB, destinationID string, capacity int, paused bool, nextEligibleTick int64) error {
	if capacity < 1 {
		return fmt.Errorf("capacity must be positive")
	}
	_, err := db.ExecContext(ctx, `UPDATE destinations SET capacity = ?, paused = ?, next_eligible_tick = ? WHERE id = ?`,
		capacity, boolInt(paused), nextEligibleTick, destinationID)
	return err
}

func DestinationCooldown(ctx context.Context, db *sql.DB, destinationID string) (int64, error) {
	var tick int64
	err := db.QueryRowContext(ctx, "SELECT next_eligible_tick FROM destinations WHERE id = ?", destinationID).Scan(&tick)
	return tick, err
}

func RecoverExpired(ctx context.Context, db *sql.DB, tick int64) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `UPDATE attempts SET completion_tick = ?, disposition = 'unknown',
		diagnostic = 'lease expired before completion' WHERE disposition = 'inflight' AND EXISTS (
			SELECT 1 FROM deliveries d WHERE d.id = attempts.delivery_id AND d.status = ?
			AND d.generation = attempts.generation AND d.lease_deadline < ?
		)`, tick, delivery.Inflight, tick)
	if err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE deliveries
		SET status = CASE WHEN attempts_in_epoch >= max_attempts THEN ? ELSE ? END,
		due_tick = ?, lease_owner = NULL, lease_deadline = NULL,
		last_error = CASE WHEN attempts_in_epoch >= max_attempts
			THEN 'lease expired; retry budget exhausted' ELSE 'lease expired' END
		WHERE status = ? AND lease_deadline < ?`,
		delivery.Terminal, delivery.RetryWait, tick, delivery.Inflight, tick)
	if err != nil {
		return 0, err
	}
	recovered, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return recovered, nil
}

func ReplayNow(ctx context.Context, db *sql.DB, deliveryID string, tick int64) (bool, error) {
	result, err := db.ExecContext(ctx, `UPDATE deliveries SET due_tick = MIN(due_tick, ?)
		WHERE id = ? AND status IN (?, ?)`, tick, deliveryID, delivery.Queued, delivery.RetryWait)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected == 1, err
}

func RepairDestination(ctx context.Context, db *sql.DB, destinationID, route string) error {
	_, err := db.ExecContext(ctx, "UPDATE destinations SET route = ? WHERE id = ?", route, destinationID)
	return err
}

func ReopenTerminal(ctx context.Context, db *sql.DB, deliveryID string, tick int64) (bool, error) {
	result, err := db.ExecContext(ctx, `UPDATE deliveries SET status = ?, due_tick = ?, retry_epoch = retry_epoch + 1,
		attempts_in_epoch = 0, last_error = '' WHERE id = ? AND status IN (?, ?)`,
		delivery.Queued, tick, deliveryID, delivery.Terminal, delivery.Quarantined)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected == 1, err
}

func Quarantine(ctx context.Context, db *sql.DB, deliveryID, reason string) (bool, error) {
	result, err := db.ExecContext(ctx, `UPDATE deliveries SET status = ?, last_error = ?
		WHERE id = ? AND status = ?`, delivery.Quarantined, reason, deliveryID, delivery.Terminal)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected == 1, err
}

func ListSnapshots(ctx context.Context, db *sql.DB) ([]delivery.Snapshot, error) {
	rows, err := db.QueryContext(ctx, `SELECT d.id, d.event_id, d.status,
		(SELECT COUNT(*) FROM attempts a WHERE a.delivery_id = d.id), d.retry_epoch, d.last_error
		FROM deliveries d ORDER BY d.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var snapshots []delivery.Snapshot
	for rows.Next() {
		var snapshot delivery.Snapshot
		if err := rows.Scan(&snapshot.DeliveryID, &snapshot.EventID, &snapshot.Status, &snapshot.Attempts,
			&snapshot.RetryEpoch, &snapshot.LastError); err != nil {
			return nil, err
		}
		snapshots = append(snapshots, snapshot)
	}
	return snapshots, rows.Err()
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func Complete(ctx context.Context, db *sql.DB, claim delivery.Claim, tick int64, statusCode int, sendErr error) error {
	return CompleteWithCooldown(ctx, db, claim, tick, statusCode, sendErr, 0)
}

func CompleteWithCooldown(ctx context.Context, db *sql.DB, claim delivery.Claim, tick int64, statusCode int, sendErr error, cooldown int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	disposition := "delivered"
	nextStatus := delivery.Delivered
	diagnostic := ""
	dueTick := tick
	if sendErr != nil || statusCode == 408 || statusCode == 429 || statusCode >= 500 {
		disposition = "retryable"
		nextStatus = delivery.RetryWait
		dueTick = tick + int64(1<<(claim.EpochAttempt-1))
		if sendErr != nil {
			diagnostic = sendErr.Error()
		} else {
			diagnostic = fmt.Sprintf("HTTP %d", statusCode)
		}
	} else if statusCode < 200 || statusCode >= 300 {
		disposition = "terminal"
		nextStatus = delivery.Terminal
		diagnostic = fmt.Sprintf("HTTP %d", statusCode)
	}
	applyCooldown := (statusCode == 429 || statusCode == 503) && cooldown > 0
	if applyCooldown {
		dueTick = max(dueTick, tick+cooldown)
	}
	if disposition == "retryable" {
		var attempts, maxAttempts int
		if err := tx.QueryRowContext(ctx, "SELECT attempts_in_epoch, max_attempts FROM deliveries WHERE id = ?", claim.DeliveryID).Scan(&attempts, &maxAttempts); err != nil {
			return err
		}
		if attempts >= maxAttempts {
			disposition = "exhausted"
			nextStatus = delivery.Terminal
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE deliveries SET status = ?, due_tick = ?, lease_owner = NULL,
		lease_deadline = NULL, last_error = ? WHERE id = ? AND status = ? AND generation = ?
		AND lease_owner = ? AND lease_deadline >= ?`, nextStatus, dueTick, diagnostic,
		claim.DeliveryID, delivery.Inflight, claim.Generation, claim.Owner, tick)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected != 1 {
		return fmt.Errorf("stale completion rejected for %s", claim.DeliveryID)
	}
	if applyCooldown {
		if _, err := tx.ExecContext(ctx, `UPDATE destinations SET next_eligible_tick = MAX(next_eligible_tick, ?)
			WHERE id = ?`, tick+cooldown, claim.Destination); err != nil {
			return err
		}
	}
	var nullableStatus any
	if statusCode != 0 {
		nullableStatus = statusCode
	}
	if _, err = tx.ExecContext(ctx, `UPDATE attempts SET completion_tick = ?, disposition = ?,
		http_status = ?, diagnostic = ? WHERE delivery_id = ? AND attempt_number = ?`,
		tick, disposition, nullableStatus, diagnostic, claim.DeliveryID, claim.Attempt); err != nil {
		return err
	}
	return tx.Commit()
}

func GetSnapshot(ctx context.Context, db *sql.DB, deliveryID string) (delivery.Snapshot, error) {
	var snapshot delivery.Snapshot
	err := db.QueryRowContext(ctx, `SELECT d.id, d.event_id, d.status,
		(SELECT COUNT(*) FROM attempts a WHERE a.delivery_id = d.id), d.retry_epoch, d.last_error
		FROM deliveries d WHERE d.id = ?`, deliveryID).Scan(&snapshot.DeliveryID, &snapshot.EventID,
		&snapshot.Status, &snapshot.Attempts, &snapshot.RetryEpoch, &snapshot.LastError)
	return snapshot, err
}

func AttemptCount(ctx context.Context, db *sql.DB, deliveryID string) (int, error) {
	var count int
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM attempts WHERE delivery_id = ?", deliveryID).Scan(&count)
	return count, err
}

func ReceiverCounts(ctx context.Context, db *sql.DB) (requests, receipts, shipments int, err error) {
	for query, target := range map[string]*int{
		"SELECT COUNT(*) FROM request_journal":   &requests,
		"SELECT COUNT(*) FROM receiver_receipts": &receipts,
		"SELECT COUNT(*) FROM shipments":         &shipments,
	} {
		if scanErr := db.QueryRowContext(ctx, query).Scan(target); scanErr != nil {
			return 0, 0, 0, scanErr
		}
	}
	return requests, receipts, shipments, nil
}

func ApplyReceiverEffect(ctx context.Context, db *sql.DB, deliveryID, payload string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err = tx.ExecContext(ctx, `INSERT INTO request_journal(delivery_id, payload, received_at)
		VALUES(?, ?, ?)`, deliveryID, payload, now); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO receiver_receipts(delivery_id, body, received_at)
		VALUES(?, ?, ?)`, deliveryID, payload, now); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO shipments(delivery_id, payload, created_at)
		VALUES(?, ?, ?)`, deliveryID, payload, now); err != nil {
		return err
	}
	return tx.Commit()
}

func JournalRejectedRequest(ctx context.Context, db *sql.DB, deliveryID string) error {
	_, err := db.ExecContext(ctx, "INSERT INTO request_journal(delivery_id, payload, received_at) VALUES(?, '', ?)",
		deliveryID, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

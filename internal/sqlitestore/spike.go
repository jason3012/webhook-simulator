package sqlitestore

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"os"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/001_spike.sql
var spikeMigration string

func Open(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=FULL",
		"PRAGMA foreign_keys=ON",
		"PRAGMA busy_timeout=5000",
	} {
		if _, err := db.ExecContext(ctx, pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("configure sqlite: %w", err)
		}
	}
	if _, err := db.ExecContext(ctx, spikeMigration); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply embedded migration: %w", err)
	}
	return db, nil
}

func SQLiteVersion(ctx context.Context, db *sql.DB) (string, error) {
	var version string
	err := db.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&version)
	return version, err
}

func WriteProbe(ctx context.Context, db *sql.DB, id string) error {
	_, err := db.ExecContext(ctx,
		"INSERT INTO spike_writes(id, writer_pid, committed_at) VALUES(?, ?, ?)",
		id, os.Getpid(), time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

func CountProbeWrites(ctx context.Context, db *sql.DB) (int, error) {
	var count int
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM spike_writes").Scan(&count)
	return count, err
}

func RecordReceipt(ctx context.Context, db *sql.DB, deliveryID, body string) error {
	_, err := db.ExecContext(ctx,
		"INSERT OR IGNORE INTO receiver_receipts(delivery_id, body, received_at) VALUES(?, ?, ?)",
		deliveryID, body, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

func CountReceipts(ctx context.Context, db *sql.DB) (int, error) {
	var count int
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM receiver_receipts").Scan(&count)
	return count, err
}

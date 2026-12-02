CREATE TABLE IF NOT EXISTS spike_writes (
    id TEXT PRIMARY KEY,
    writer_pid INTEGER NOT NULL,
    committed_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS receiver_receipts (
    delivery_id TEXT PRIMARY KEY,
    body TEXT NOT NULL,
    received_at TEXT NOT NULL
);

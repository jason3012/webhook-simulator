CREATE TABLE IF NOT EXISTS events (
    id TEXT PRIMARY KEY,
    payload TEXT NOT NULL,
    payload_hash TEXT NOT NULL,
    created_tick INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS destinations (
    id TEXT PRIMARY KEY,
    route TEXT NOT NULL,
    paused INTEGER NOT NULL DEFAULT 0,
    capacity INTEGER NOT NULL DEFAULT 1,
    next_eligible_tick INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS deliveries (
    id TEXT PRIMARY KEY,
    event_id TEXT NOT NULL REFERENCES events(id),
    destination_id TEXT NOT NULL REFERENCES destinations(id),
    status TEXT NOT NULL,
    due_tick INTEGER NOT NULL,
    generation INTEGER NOT NULL DEFAULT 0,
    lease_owner TEXT,
    lease_deadline INTEGER,
    retry_epoch INTEGER NOT NULL DEFAULT 1,
    attempts_in_epoch INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL,
    last_error TEXT NOT NULL DEFAULT '',
    UNIQUE(event_id, destination_id)
);

CREATE INDEX IF NOT EXISTS deliveries_due_idx ON deliveries(status, due_tick);
CREATE INDEX IF NOT EXISTS deliveries_destination_idx ON deliveries(destination_id, status);
CREATE INDEX IF NOT EXISTS deliveries_lease_idx ON deliveries(status, lease_deadline);

CREATE TABLE IF NOT EXISTS attempts (
    delivery_id TEXT NOT NULL REFERENCES deliveries(id),
    attempt_number INTEGER NOT NULL,
    generation INTEGER NOT NULL,
    owner TEXT NOT NULL,
    claim_tick INTEGER NOT NULL,
    completion_tick INTEGER,
    disposition TEXT NOT NULL DEFAULT 'inflight',
    http_status INTEGER,
    diagnostic TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(delivery_id, attempt_number)
);

CREATE TABLE IF NOT EXISTS shipments (
    delivery_id TEXT PRIMARY KEY,
    payload TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS request_journal (
    sequence INTEGER PRIMARY KEY AUTOINCREMENT,
    delivery_id TEXT NOT NULL,
    payload TEXT NOT NULL,
    received_at TEXT NOT NULL
);

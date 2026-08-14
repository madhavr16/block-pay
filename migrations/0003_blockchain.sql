ALTER TABLE payments
    ADD COLUMN IF NOT EXISTS blockchain_tx_hash TEXT;

CREATE TABLE IF NOT EXISTS blockchain_settlements (
    id TEXT PRIMARY KEY,
    payment_id TEXT NOT NULL REFERENCES payments(id) ON DELETE CASCADE,
    merchant_id TEXT NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL,
    status TEXT NOT NULL,
    attempt_count INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL,
    tx_hash TEXT,
    last_error TEXT,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_blockchain_settlements_status_next_attempt
    ON blockchain_settlements (status, next_attempt_at);

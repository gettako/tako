-- +goose Up
-- Table: enrollment_tokens (single-use expiring agent enrollment tokens issued via console)
CREATE TABLE IF NOT EXISTS enrollment_tokens (
    token_hash TEXT PRIMARY KEY,
    expires_at TEXT NOT NULL,
    used_at TEXT,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_enrollment_tokens_expires_at ON enrollment_tokens(expires_at);

-- +goose Down
DROP TABLE IF EXISTS enrollment_tokens;

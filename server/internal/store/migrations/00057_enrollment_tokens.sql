-- +goose Up

CREATE TABLE enrollment_tokens (
    token_hash TEXT PRIMARY KEY,
    expires_at TEXT NOT NULL,
    used_at TEXT,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    node_id TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_enrollment_tokens_expires_at ON enrollment_tokens(expires_at);

-- +goose Down
DROP TABLE enrollment_tokens;

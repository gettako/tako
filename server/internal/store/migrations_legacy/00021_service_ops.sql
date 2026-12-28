-- +goose Up
-- Operator memory for a service: whether it is pinned to the top of its lists, and a free-text
-- note. Plain stored fields; neither affects deploys, routing or status.
CREATE TABLE IF NOT EXISTS service_ops (
    service_id TEXT PRIMARY KEY REFERENCES services(id) ON DELETE CASCADE,
    pinned INTEGER NOT NULL DEFAULT 0,
    notes TEXT NOT NULL DEFAULT '',
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE IF EXISTS service_ops;

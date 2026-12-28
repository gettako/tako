-- +goose Up

CREATE TABLE service_ops (
    service_id TEXT PRIMARY KEY REFERENCES services(id) ON DELETE CASCADE,
    pinned INTEGER NOT NULL DEFAULT 0,
    notes TEXT NOT NULL DEFAULT '',
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE service_ops;

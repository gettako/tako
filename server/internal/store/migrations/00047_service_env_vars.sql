-- +goose Up

CREATE TABLE service_env_vars (
    id TEXT PRIMARY KEY,
    service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    is_secret INTEGER NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(service_id, key)
);

CREATE INDEX idx_service_env_vars_service_id ON service_env_vars(service_id);

-- +goose Down
DROP TABLE service_env_vars;

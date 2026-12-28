-- +goose Up

CREATE TABLE service_restores (
    id TEXT PRIMARY KEY,
    service_id TEXT NOT NULL, -- the service that is restored into
    source_service_id TEXT NOT NULL,
    backup_id TEXT NOT NULL,
    database_name TEXT NOT NULL DEFAULT '', -- empty for all databases
    status TEXT NOT NULL DEFAULT 'running',
    step TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    started_at TEXT NOT NULL,
    completed_at TEXT NOT NULL DEFAULT '',
    FOREIGN KEY (service_id) REFERENCES services(id) ON DELETE CASCADE
);

CREATE INDEX idx_service_restores_source ON service_restores(source_service_id, started_at);

-- +goose Down
DROP TABLE service_restores;

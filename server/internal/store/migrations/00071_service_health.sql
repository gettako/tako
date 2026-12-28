-- +goose Up

CREATE TABLE service_health (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    state TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    at INTEGER NOT NULL
);

CREATE INDEX idx_service_health_service ON service_health(service_id, at);

-- +goose Down
DROP TABLE service_health;

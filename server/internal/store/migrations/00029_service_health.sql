-- +goose Up
-- One row per change of a service's health, never one per check. at is in Unix milliseconds.
CREATE TABLE service_health (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    state TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    at INTEGER NOT NULL
);
CREATE INDEX idx_service_health_service ON service_health(service_id, at);

-- When health was last checked, to tell an outage of the master from a quiet service.
CREATE TABLE service_health_clock (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    checked_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE service_health_clock;
DROP TABLE service_health;

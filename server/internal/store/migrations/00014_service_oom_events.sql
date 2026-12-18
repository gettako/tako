-- +goose Up
-- Processes the kernel killed in a service's container for exceeding its memory limit,
-- reported by the node's agent. Docker restarts the container, so nothing else records it.
CREATE TABLE service_oom_events (
    id TEXT PRIMARY KEY,
    service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    node_id TEXT NOT NULL,
    container_name TEXT NOT NULL,
    occurred_at DATETIME NOT NULL,
    UNIQUE (service_id, container_name, occurred_at)
);
CREATE INDEX idx_service_oom_events_service ON service_oom_events(service_id, occurred_at);

-- +goose Down
DROP TABLE service_oom_events;

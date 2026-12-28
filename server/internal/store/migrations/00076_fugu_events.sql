-- +goose Up

CREATE TABLE fugu_events (
    seq INTEGER PRIMARY KEY,
    id TEXT NOT NULL UNIQUE,
    service_id TEXT NOT NULL,
    at INTEGER NOT NULL,
    action TEXT NOT NULL,
    client_ip TEXT NOT NULL,
    method TEXT NOT NULL,
    host TEXT NOT NULL,
    path TEXT NOT NULL,
    rules TEXT NOT NULL,
    query TEXT NOT NULL DEFAULT '',
    user_agent TEXT NOT NULL DEFAULT '',
    engine_ms INTEGER,
    attack TEXT NOT NULL DEFAULT '',
    group_id TEXT NOT NULL DEFAULT '',
    FOREIGN KEY (service_id) REFERENCES services(id) ON DELETE CASCADE
);

CREATE INDEX idx_fugu_events_service ON fugu_events(service_id, seq);
CREATE INDEX idx_fugu_events_at ON fugu_events(at);
CREATE INDEX idx_fugu_events_visitor ON fugu_events(service_id, client_ip, action, attack);
CREATE INDEX idx_fugu_events_group ON fugu_events(group_id);

-- +goose Down
DROP TABLE fugu_events;

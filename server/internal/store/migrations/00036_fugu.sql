-- +goose Up
-- Nodes with Fugu. The policy is the last one made for the node, its revision rises with each change.
CREATE TABLE node_fugu (
    node_id TEXT PRIMARY KEY,
    revision INTEGER NOT NULL DEFAULT 0,
    policy TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    -- What the agent reports, and the engine Fugu cannot reach.
    status TEXT NOT NULL DEFAULT '',
    engine_down TEXT NOT NULL DEFAULT '',
    FOREIGN KEY (node_id) REFERENCES nodes(id) ON DELETE CASCADE
);

-- Services that go or went through Fugu. They keep this when they move or their node loses Fugu.
CREATE TABLE service_fugu (
    service_id TEXT PRIMARY KEY,
    settings TEXT NOT NULL,
    FOREIGN KEY (service_id) REFERENCES services(id) ON DELETE CASCADE
);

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
    FOREIGN KEY (service_id) REFERENCES services(id) ON DELETE CASCADE
);

CREATE INDEX idx_fugu_events_service ON fugu_events(service_id, seq);
CREATE INDEX idx_fugu_events_at ON fugu_events(at);

-- +goose Down
DROP TABLE fugu_events;
DROP TABLE service_fugu;
DROP TABLE node_fugu;

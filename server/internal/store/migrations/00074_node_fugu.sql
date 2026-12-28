-- +goose Up

CREATE TABLE node_fugu (
    node_id TEXT PRIMARY KEY,
    revision INTEGER NOT NULL DEFAULT 0,
    policy TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    -- What the agent reports, and the engine Fugu cannot reach.
    status TEXT NOT NULL DEFAULT '',
    engine_down TEXT NOT NULL DEFAULT '',
    started_at INTEGER NOT NULL DEFAULT 0,
    FOREIGN KEY (node_id) REFERENCES nodes(id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE node_fugu;

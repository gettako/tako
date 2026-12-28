-- +goose Up

CREATE TABLE node_retention_policies (
    node_id TEXT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
    keep_image_versions INTEGER NOT NULL DEFAULT 3,
    auto_prune_threshold_percent REAL NOT NULL DEFAULT 85.0,
    prune_build_cache INTEGER NOT NULL DEFAULT 1,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE node_retention_policies;

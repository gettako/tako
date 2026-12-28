-- +goose Up

-- What the node showed at the last heartbeat and since when, in milliseconds.
ALTER TABLE node_fugu ADD COLUMN health TEXT NOT NULL DEFAULT '';
ALTER TABLE node_fugu ADD COLUMN health_since INTEGER NOT NULL DEFAULT 0;
-- When the last outage of CrowdSec ended.
ALTER TABLE node_fugu ADD COLUMN engine_up_at INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE node_fugu DROP COLUMN engine_up_at;
ALTER TABLE node_fugu DROP COLUMN health_since;
ALTER TABLE node_fugu DROP COLUMN health;

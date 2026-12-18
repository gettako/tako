-- +goose Up
-- Build identity each agent reports: git commit, channel (dev, nightly, stable) and build time.
-- Empty for agents that predate the report.
ALTER TABLE nodes ADD COLUMN agent_commit TEXT NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN agent_channel TEXT NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN agent_build_time TEXT NOT NULL DEFAULT '';

-- +goose Down
SELECT 1;

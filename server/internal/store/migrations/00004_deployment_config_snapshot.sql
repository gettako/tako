-- +goose Up
-- Persist per-deployment runtime/healthcheck config snapshot and trigger origin
-- so rollbacks restore the exact last known-good config and never loop.
ALTER TABLE deployments ADD COLUMN config_snapshot TEXT NOT NULL DEFAULT '';
ALTER TABLE deployments ADD COLUMN trigger TEXT NOT NULL DEFAULT 'manual';

-- +goose Down
SELECT 1;

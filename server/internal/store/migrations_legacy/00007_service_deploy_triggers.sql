-- +goose Up
-- Add watch paths and branch/tag auto-deploy trigger settings to services.
ALTER TABLE services ADD COLUMN watch_paths TEXT NOT NULL DEFAULT '[]';
ALTER TABLE services ADD COLUMN trigger_type TEXT NOT NULL DEFAULT 'push';
ALTER TABLE services ADD COLUMN tag_pattern TEXT NOT NULL DEFAULT '';

-- +goose Down
SELECT 1;

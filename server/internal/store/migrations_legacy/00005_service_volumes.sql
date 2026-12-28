-- +goose Up
-- Persist explicit persistent volume and host bind mounts per service as a JSON array.
ALTER TABLE services ADD COLUMN volumes TEXT NOT NULL DEFAULT '[]';

-- +goose Down
SELECT 1;

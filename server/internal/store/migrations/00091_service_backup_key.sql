-- +goose Up
-- Where the copy is in the bucket. Empty for a backup from before this: it is at the root, under its
-- file name.
ALTER TABLE service_backups ADD COLUMN s3_key TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE service_backups DROP COLUMN s3_key;

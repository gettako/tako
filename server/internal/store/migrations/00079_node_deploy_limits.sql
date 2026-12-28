-- +goose Up

-- The least a node has to have free for a deployment to start. 0 is no limit.
ALTER TABLE nodes ADD COLUMN min_free_disk_mb INTEGER NOT NULL DEFAULT 1024;
ALTER TABLE nodes ADD COLUMN min_free_memory_mb INTEGER NOT NULL DEFAULT 100;

-- +goose Down
ALTER TABLE nodes DROP COLUMN min_free_memory_mb;
ALTER TABLE nodes DROP COLUMN min_free_disk_mb;

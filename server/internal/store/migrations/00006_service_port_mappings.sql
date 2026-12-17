-- +goose Up
-- Persist multi-port TCP/UDP host-to-container port mappings per service as a JSON array.
ALTER TABLE services ADD COLUMN port_mappings TEXT NOT NULL DEFAULT '[]';

-- +goose Down
SELECT 1;

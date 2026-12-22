-- +goose Up
-- Set while a node is being emptied: nothing new is deployed to it.
ALTER TABLE nodes ADD COLUMN draining INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE nodes DROP COLUMN draining;

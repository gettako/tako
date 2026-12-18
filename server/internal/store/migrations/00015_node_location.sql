-- +goose Up
-- Where a node sits on the world map, set by the user. NULL coordinates mean
-- the node has not been placed; nothing is derived from its IP address.
ALTER TABLE nodes ADD COLUMN latitude REAL;
ALTER TABLE nodes ADD COLUMN longitude REAL;
ALTER TABLE nodes ADD COLUMN location_city TEXT NOT NULL DEFAULT '';

-- +goose Down
SELECT 1;

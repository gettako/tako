-- +goose Up
-- The country a node's public IP resolves to in the bundled offline database, and whether the
-- location is still automatic. A node the user placed or labelled by hand is 'manual' and the
-- resolver never touches it again.
ALTER TABLE nodes ADD COLUMN location_country TEXT NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN location_source TEXT NOT NULL DEFAULT 'auto';
-- Nodes the user placed before this column existed keep their placement.
UPDATE nodes SET location_source = 'manual' WHERE latitude IS NOT NULL OR location_city != '';

-- +goose Down
SELECT 1;

-- +goose Up
-- The hostname the agent reports. `name` is what the console shows and an operator may change it.
ALTER TABLE nodes ADD COLUMN hostname TEXT NOT NULL DEFAULT '';
-- Before this, a name equal to the id was a node that never reported a hostname.
UPDATE nodes SET hostname = name WHERE name <> id;

-- +goose Down
ALTER TABLE nodes DROP COLUMN hostname;

-- +goose Up
-- The query of a request that matched a rule, without credentials. Fugu leaves those out.
ALTER TABLE fugu_events ADD COLUMN query TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE fugu_events DROP COLUMN query;

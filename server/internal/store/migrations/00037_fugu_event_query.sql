-- +goose Up
-- The query and user agent of a request that matched a rule, without credentials.
ALTER TABLE fugu_events ADD COLUMN query TEXT NOT NULL DEFAULT '';
ALTER TABLE fugu_events ADD COLUMN user_agent TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE fugu_events DROP COLUMN user_agent;
ALTER TABLE fugu_events DROP COLUMN query;

-- +goose Up
-- What ends the bans of Fugu, in Unix milliseconds: its last start on the node, and the last change of
-- the mode or the length of the bans of a service.
ALTER TABLE node_fugu ADD COLUMN started_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE service_fugu ADD COLUMN bans_from INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE service_fugu DROP COLUMN bans_from;
ALTER TABLE node_fugu DROP COLUMN started_at;

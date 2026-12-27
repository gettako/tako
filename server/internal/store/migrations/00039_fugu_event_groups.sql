-- +goose Up
-- How long the check took. NULL when Fugu did not say.
ALTER TABLE fugu_events ADD COLUMN engine_ms INTEGER;
-- The kind of attack, and the ID of the first event of the group: the same visitor, service, result and
-- kind without a long pause. Older events are each a group of their own.
ALTER TABLE fugu_events ADD COLUMN attack TEXT NOT NULL DEFAULT '';
ALTER TABLE fugu_events ADD COLUMN group_id TEXT NOT NULL DEFAULT '';
UPDATE fugu_events SET group_id = id;
CREATE INDEX idx_fugu_events_visitor ON fugu_events(service_id, client_ip, action, attack);
CREATE INDEX idx_fugu_events_group ON fugu_events(group_id);

-- +goose Down
DROP INDEX idx_fugu_events_group;
DROP INDEX idx_fugu_events_visitor;
ALTER TABLE fugu_events DROP COLUMN group_id;
ALTER TABLE fugu_events DROP COLUMN attack;
ALTER TABLE fugu_events DROP COLUMN engine_ms;

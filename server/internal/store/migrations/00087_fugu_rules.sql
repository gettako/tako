-- +goose Up
-- What an operator allows or refuses before CrowdSec is asked. The first rule that matches decides.
CREATE TABLE fugu_rules (
    id TEXT PRIMARY KEY,
    position INTEGER NOT NULL,
    name TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('allow', 'watch', 'deny')),
    enabled INTEGER NOT NULL DEFAULT 1,
    service_id TEXT REFERENCES services(id) ON DELETE CASCADE, -- NULL is for all services
    conditions TEXT NOT NULL, -- JSON: groups of conditions
    since INTEGER NOT NULL,
    until INTEGER NOT NULL DEFAULT 0 -- 0 is for good
);

-- The addresses that a service never checked were a setting of the service. Each list becomes a rule
-- that allows any of them.
INSERT INTO fugu_rules (id, position, name, action, service_id, conditions, since)
SELECT upper(hex(randomblob(13))), row_number() OVER (ORDER BY s.name, s.id), 'Allowed addresses', 'allow', s.id,
    (SELECT json_group_array(json_array(json_object('field', 'ip', 'is', 'in', 'value', a.value))) FROM json_each(f.settings, '$.allow') a),
    CAST(strftime('%s', 'now') AS INTEGER) * 1000
FROM service_fugu f JOIN services s ON s.id = f.service_id WHERE json_array_length(f.settings, '$.allow') > 0;
UPDATE service_fugu SET settings = json_remove(settings, '$.allow');

-- +goose Down
DROP TABLE fugu_rules;

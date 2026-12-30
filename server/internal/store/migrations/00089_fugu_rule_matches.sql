-- +goose Up
-- How many requests a rule decided. Each node reports its own, and may send a report twice.
CREATE TABLE fugu_rule_matches (
    rule_id TEXT NOT NULL REFERENCES fugu_rules(id) ON DELETE CASCADE,
    node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    count INTEGER NOT NULL,
    last_at INTEGER NOT NULL, -- of the last report
    PRIMARY KEY (rule_id, node_id)
);

-- +goose Down
DROP TABLE fugu_rule_matches;

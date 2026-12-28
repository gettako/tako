-- +goose Up

-- The bans of each service, which the policy of Fugu carries over a restart.
CREATE TABLE fugu_bans (
    id TEXT PRIMARY KEY,
    service_id TEXT NOT NULL,
    address TEXT NOT NULL, -- a whole /64 for IPv6
    host TEXT NOT NULL DEFAULT '',
    since INTEGER NOT NULL,
    until INTEGER NOT NULL,
    -- Before until, when it was lifted or a setting ended it. 0 while it goes on.
    ended_at INTEGER NOT NULL DEFAULT 0,
    manual INTEGER NOT NULL DEFAULT 0,
    FOREIGN KEY (service_id) REFERENCES services(id) ON DELETE CASCADE
);

CREATE INDEX idx_fugu_bans_service ON fugu_bans(service_id, until);

ALTER TABLE node_fugu DROP COLUMN started_at;

-- +goose Down
ALTER TABLE node_fugu ADD COLUMN started_at INTEGER NOT NULL DEFAULT 0;
DROP TABLE fugu_bans;

-- +goose Up
-- What an operator allowed or banned for all services of the cluster.
CREATE TABLE fugu_networks (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('allow', 'ban')),
    network TEXT NOT NULL,
    since INTEGER NOT NULL,
    until INTEGER NOT NULL DEFAULT 0, -- 0 is for good
    UNIQUE (kind, network)
);

-- +goose Down
DROP TABLE fugu_networks;

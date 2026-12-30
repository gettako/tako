-- +goose Up
-- Domains whose DNS pointed at the node of their service, and what is wrong since it stopped.
CREATE TABLE domain_dns (
    domain TEXT NOT NULL,
    service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    problem TEXT NOT NULL DEFAULT '',
    since TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (domain, service_id)
);

-- +goose Down
DROP TABLE domain_dns;

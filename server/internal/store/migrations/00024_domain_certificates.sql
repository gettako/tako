-- +goose Up
-- The certificate Traefik served for a domain at the last check. Keyed by name because editing a
-- service's domains recreates their rows. notified is the last state an alert was sent for.
CREATE TABLE IF NOT EXISTS domain_certificates (
    domain TEXT PRIMARY KEY,
    service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    issuer TEXT NOT NULL DEFAULT '',
    not_before TEXT NOT NULL DEFAULT '',
    not_after TEXT NOT NULL DEFAULT '',
    problem TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    checked_at TEXT NOT NULL,
    notified TEXT NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE IF EXISTS domain_certificates;

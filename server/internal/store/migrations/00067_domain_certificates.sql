-- +goose Up

CREATE TABLE domain_certificates (
    domain TEXT PRIMARY KEY,
    service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    issuer TEXT NOT NULL DEFAULT '',
    not_before TEXT NOT NULL DEFAULT '',
    not_after TEXT NOT NULL DEFAULT '',
    problem TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    checked_at TEXT NOT NULL,
    notified TEXT NOT NULL DEFAULT '',
    told TEXT NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE domain_certificates;

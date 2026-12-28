-- +goose Up

CREATE TABLE service_domains (
    id TEXT PRIMARY KEY,
    service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    domain TEXT NOT NULL UNIQUE,
    ssl INTEGER NOT NULL DEFAULT 1,
    is_primary INTEGER NOT NULL DEFAULT 0,
    port INTEGER NOT NULL DEFAULT 80,
    path TEXT NOT NULL DEFAULT '/',
    certificate_type TEXT NOT NULL DEFAULT 'letsencrypt',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    target_service TEXT NOT NULL DEFAULT '',
    internal_path TEXT NOT NULL DEFAULT '/',
    basic_auth TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_service_domains_service_id ON service_domains(service_id);

-- +goose Down
DROP TABLE service_domains;

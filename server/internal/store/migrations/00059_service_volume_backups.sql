-- +goose Up

CREATE TABLE service_volume_backups (
    id TEXT PRIMARY KEY,
    service_id TEXT NOT NULL,
    config_id TEXT NOT NULL DEFAULT '',
    volume_source TEXT NOT NULL,
    volume_target TEXT NOT NULL,
    volume_type TEXT NOT NULL DEFAULT 'volume',
    filename TEXT NOT NULL,
    s3_key TEXT NOT NULL DEFAULT '',
    destination_bucket_id TEXT NOT NULL DEFAULT '',
    size_bytes INTEGER NOT NULL DEFAULT 0,
    checksum TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'running',
    storage_source TEXT NOT NULL DEFAULT 'local',
    error_message TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    completed_at TEXT NOT NULL DEFAULT '',
    FOREIGN KEY (service_id) REFERENCES services(id) ON DELETE CASCADE
);

CREATE INDEX idx_vol_backups_service_created ON service_volume_backups(service_id, created_at DESC);

-- +goose Down
DROP TABLE service_volume_backups;

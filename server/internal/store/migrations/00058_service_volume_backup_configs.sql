-- +goose Up

CREATE TABLE service_volume_backup_configs (
    id TEXT PRIMARY KEY,
    service_id TEXT NOT NULL,
    volume_source TEXT NOT NULL,
    volume_target TEXT NOT NULL,
    volume_type TEXT NOT NULL DEFAULT 'volume',
    enabled INTEGER NOT NULL DEFAULT 0,
    cron_schedule TEXT NOT NULL DEFAULT '0 3 * * *',
    retention_count INTEGER NOT NULL DEFAULT 7,
    destination_bucket_id TEXT NOT NULL DEFAULT '',
    prefix TEXT NOT NULL DEFAULT '',
    last_backup_at TEXT NOT NULL DEFAULT '',
    last_backup_status TEXT NOT NULL DEFAULT 'idle',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (service_id) REFERENCES services(id) ON DELETE CASCADE
);

CREATE INDEX idx_vol_backup_configs_service ON service_volume_backup_configs(service_id);

-- +goose Down
DROP TABLE service_volume_backup_configs;

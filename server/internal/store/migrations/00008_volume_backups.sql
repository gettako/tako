-- +goose Up
-- Per-service persistent volume backup schedules and execution history.
CREATE TABLE IF NOT EXISTS service_volume_backup_configs (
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

CREATE TABLE IF NOT EXISTS service_volume_backups (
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

CREATE INDEX IF NOT EXISTS idx_vol_backup_configs_service ON service_volume_backup_configs(service_id);
CREATE INDEX IF NOT EXISTS idx_vol_backups_service_created ON service_volume_backups(service_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS service_volume_backups;
DROP TABLE IF EXISTS service_volume_backup_configs;

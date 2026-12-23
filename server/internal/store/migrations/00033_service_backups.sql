-- +goose Up
-- Runs of the database backup plans, which are stored in cluster_settings. The retention only deletes
-- archives listed here. A completed run with an error_message has no S3 copy.
CREATE TABLE IF NOT EXISTS service_backups (
    id TEXT PRIMARY KEY,
    service_id TEXT NOT NULL,
    plan_id TEXT NOT NULL DEFAULT '',
    filename TEXT NOT NULL,
    s3_bucket_id TEXT NOT NULL DEFAULT '',
    size_bytes INTEGER NOT NULL DEFAULT 0,
    checksum TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'running',
    error_message TEXT NOT NULL DEFAULT '',
    started_at TEXT NOT NULL,
    completed_at TEXT NOT NULL DEFAULT '',
    FOREIGN KEY (service_id) REFERENCES services(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_service_backups_plan ON service_backups(service_id, plan_id, status);

-- +goose Down
DROP TABLE IF EXISTS service_backups;

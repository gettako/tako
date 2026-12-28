-- +goose Up

CREATE TABLE cron_job_runs (
    id TEXT PRIMARY KEY,
    cron_job_id TEXT NOT NULL REFERENCES cron_jobs(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'running',
    exit_code INTEGER NOT NULL DEFAULT 0,
    output TEXT NOT NULL DEFAULT '',
    started_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    finished_at DATETIME
);

CREATE INDEX idx_cron_job_runs_cron_job_id ON cron_job_runs(cron_job_id);

-- +goose Down
DROP TABLE cron_job_runs;

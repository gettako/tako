-- +goose Up

CREATE TABLE notification_failures (
    channel TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    error TEXT NOT NULL,
    failed_at TEXT NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 1
);

-- +goose Down
DROP TABLE notification_failures;

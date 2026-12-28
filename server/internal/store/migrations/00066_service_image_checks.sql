-- +goose Up

CREATE TABLE service_image_checks (
    service_id TEXT PRIMARY KEY REFERENCES services(id) ON DELETE CASCADE,
    image TEXT NOT NULL,
    running_digest TEXT NOT NULL DEFAULT '',
    latest_digest TEXT NOT NULL DEFAULT '',
    update_available INTEGER NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    checked_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE service_image_checks;

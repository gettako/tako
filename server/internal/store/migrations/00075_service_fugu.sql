-- +goose Up

CREATE TABLE service_fugu (
    service_id TEXT PRIMARY KEY,
    settings TEXT NOT NULL,
    bans_from INTEGER NOT NULL DEFAULT 0,
    FOREIGN KEY (service_id) REFERENCES services(id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE service_fugu;

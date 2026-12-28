-- +goose Up

CREATE TABLE service_health_clock (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    checked_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE service_health_clock;

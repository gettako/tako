-- +goose Up

CREATE TABLE service_rate_limits (
    service_id TEXT PRIMARY KEY,
    average INTEGER NOT NULL,  -- per second
    burst INTEGER NOT NULL,
    FOREIGN KEY (service_id) REFERENCES services(id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE service_rate_limits;

-- +goose Up
-- The address of a service that runs outside Tako. Tako only sends its domains there.
CREATE TABLE service_upstreams (
    service_id TEXT PRIMARY KEY REFERENCES services(id) ON DELETE CASCADE,
    url TEXT NOT NULL
);

-- +goose Down
DROP TABLE service_upstreams;

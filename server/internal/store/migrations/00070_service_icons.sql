-- +goose Up

CREATE TABLE service_icons (
    service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    source TEXT NOT NULL CHECK (source IN ('upload', 'favicon')),
    domain TEXT NOT NULL DEFAULT '',  -- the domain a favicon was fetched from
    content_type TEXT NOT NULL,
    data BLOB NOT NULL,
    updated_at INTEGER NOT NULL,  -- unix milliseconds
    PRIMARY KEY (service_id, source)
);

-- +goose Down
DROP TABLE service_icons;

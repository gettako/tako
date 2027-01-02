-- +goose Up
-- Since when the service has its mode and detection, in Unix milliseconds. 0 for long ago.
ALTER TABLE service_fugu ADD COLUMN settings_from INTEGER NOT NULL DEFAULT 0;
-- The last trial of the strict profile, and its end while it goes on.
ALTER TABLE service_fugu ADD COLUMN strict_from INTEGER NOT NULL DEFAULT 0;
ALTER TABLE service_fugu ADD COLUMN strict_until INTEGER NOT NULL DEFAULT 0;

-- What the strict profile would have refused during a trial. These are no attacks, so they are apart
-- from fugu_events.
CREATE TABLE fugu_strict_finds (
    seq INTEGER PRIMARY KEY,
    id TEXT NOT NULL UNIQUE,
    service_id TEXT NOT NULL,
    at INTEGER NOT NULL,
    action TEXT NOT NULL,
    client_ip TEXT NOT NULL,
    method TEXT NOT NULL,
    path TEXT NOT NULL,
    query TEXT NOT NULL,
    rules TEXT NOT NULL,
    FOREIGN KEY (service_id) REFERENCES services(id) ON DELETE CASCADE
);

CREATE INDEX idx_fugu_strict_finds_service ON fugu_strict_finds(service_id, seq);

-- +goose Down
DROP TABLE fugu_strict_finds;
ALTER TABLE service_fugu DROP COLUMN strict_until;
ALTER TABLE service_fugu DROP COLUMN strict_from;
ALTER TABLE service_fugu DROP COLUMN settings_from;

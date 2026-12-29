-- +goose Up
CREATE TABLE maintenance_bypass_links (
    id TEXT PRIMARY KEY,
    service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    domain_id TEXT NOT NULL REFERENCES service_domains(id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL
);
CREATE INDEX idx_maintenance_bypass_service ON maintenance_bypass_links(service_id, expires_at);

-- +goose StatementBegin
CREATE TRIGGER clear_maintenance_bypass_links
AFTER UPDATE OF maintenance_mode ON services
WHEN OLD.maintenance_mode <> 0 AND NEW.maintenance_mode = 0
BEGIN
    DELETE FROM maintenance_bypass_links WHERE service_id = NEW.id;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER clear_maintenance_bypass_links;
DROP TABLE maintenance_bypass_links;

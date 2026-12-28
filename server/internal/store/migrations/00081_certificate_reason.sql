-- +goose Up
-- Why Traefik could not get or renew the certificate, in its own words.
ALTER TABLE domain_certificates ADD COLUMN reason TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE domain_certificates DROP COLUMN reason;

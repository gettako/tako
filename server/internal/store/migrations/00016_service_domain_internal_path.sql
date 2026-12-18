-- +goose Up
-- Path the service sees in place of the routed path prefix. '/' strips the prefix.
ALTER TABLE service_domains ADD COLUMN internal_path TEXT NOT NULL DEFAULT '/';

-- +goose Down
SELECT 1;

-- +goose Up
-- Compose services pick which compose service a domain routes to. Empty = legacy / non-Compose.
ALTER TABLE service_domains ADD COLUMN target_service TEXT NOT NULL DEFAULT '';

-- +goose Down
SELECT 1;

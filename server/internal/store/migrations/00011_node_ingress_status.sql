-- +goose Up
-- Whether the node can route public traffic: active, disabled (worker installed with
-- --no-traefik) or degraded (Traefik expected but not running). Existing nodes are active.
ALTER TABLE nodes ADD COLUMN ingress_status TEXT NOT NULL DEFAULT 'active';

-- +goose Down
SELECT 1;

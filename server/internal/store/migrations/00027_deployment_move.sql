-- +goose Up
-- Set on a deployment that moves its service: the node it deploys to. The service itself stays on
-- its old node until the deployment is live.
ALTER TABLE deployments ADD COLUMN move_to TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE deployments DROP COLUMN move_to;

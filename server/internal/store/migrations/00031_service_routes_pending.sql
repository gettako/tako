-- +goose Up
-- Set while a node still has to receive the routes of a service, because it was offline or failed to
-- write them. They are sent again when its agent reconnects.
ALTER TABLE services ADD COLUMN routes_pending INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE services DROP COLUMN routes_pending;

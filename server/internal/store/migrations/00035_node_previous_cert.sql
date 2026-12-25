-- +goose Up
-- The certificate a renewal replaces, accepted until the new one is first seen. Empty otherwise.
ALTER TABLE nodes ADD COLUMN cert_previous TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE nodes DROP COLUMN cert_previous;

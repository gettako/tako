-- +goose Up
-- The SHA-256 of the token in the link. Empty for a link of before this column, which is signed instead.
ALTER TABLE maintenance_bypass_links ADD COLUMN token_hash TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE maintenance_bypass_links DROP COLUMN token_hash;

-- +goose Up
-- JSON array of "user:bcrypt" entries allowed in through HTTP basic auth. '' leaves the domain open.
ALTER TABLE service_domains ADD COLUMN basic_auth TEXT NOT NULL DEFAULT '';

-- +goose Down
SELECT 1;

-- +goose Up
-- The key that reads the repository of a service over SSH. The private half is encrypted.
CREATE TABLE service_deploy_keys (
    service_id TEXT PRIMARY KEY REFERENCES services(id) ON DELETE CASCADE,
    public_key TEXT NOT NULL,
    private_key TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE service_deploy_keys;

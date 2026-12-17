-- +goose Up
-- Internal CA and server certificate for agent mTLS. The CA key is stored encrypted.
CREATE TABLE IF NOT EXISTS pki_authority (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    ca_cert_pem TEXT NOT NULL,
    ca_key_enc TEXT NOT NULL,
    server_cert_pem TEXT NOT NULL DEFAULT '',
    server_key_enc TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Serial of the only certificate currently accepted for the node.
ALTER TABLE nodes ADD COLUMN cert_serial TEXT NOT NULL DEFAULT '';

-- Non-empty node_id binds the token to that node (re-enroll, master bootstrap).
ALTER TABLE enrollment_tokens ADD COLUMN node_id TEXT NOT NULL DEFAULT '';

-- +goose Down
DROP TABLE IF EXISTS pki_authority;

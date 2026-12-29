-- +goose Up
ALTER TABLE pki_authority ADD COLUMN next_ca_cert_pem TEXT NOT NULL DEFAULT '';
ALTER TABLE pki_authority ADD COLUMN next_ca_key_enc TEXT NOT NULL DEFAULT '';
ALTER TABLE pki_authority ADD COLUMN original_ca_cert_pem TEXT NOT NULL DEFAULT '';

CREATE TABLE pki_rotation_nodes (
    node_id TEXT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
    serial TEXT NOT NULL,
    previous_serial TEXT NOT NULL DEFAULT '',
    verified INTEGER NOT NULL DEFAULT 0
);

-- +goose Down
DROP TABLE pki_rotation_nodes;
ALTER TABLE pki_authority DROP COLUMN original_ca_cert_pem;
ALTER TABLE pki_authority DROP COLUMN next_ca_key_enc;
ALTER TABLE pki_authority DROP COLUMN next_ca_cert_pem;

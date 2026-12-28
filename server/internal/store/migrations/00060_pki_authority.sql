-- +goose Up

CREATE TABLE pki_authority (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    ca_cert_pem TEXT NOT NULL,
    ca_key_enc TEXT NOT NULL,
    server_cert_pem TEXT NOT NULL DEFAULT '',
    server_key_enc TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE pki_authority;

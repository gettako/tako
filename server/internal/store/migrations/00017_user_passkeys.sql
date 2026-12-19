-- +goose Up
-- WebAuthn credentials, one row per passkey and bound to the user who registered it.
-- credential holds the public key and signature counter as the WebAuthn library stores them.
CREATE TABLE IF NOT EXISTS user_passkeys (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    credential_id TEXT NOT NULL UNIQUE,
    credential TEXT NOT NULL,
    name TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_used_at DATETIME
);
CREATE INDEX IF NOT EXISTS idx_user_passkeys_user ON user_passkeys(user_id);

-- The old global list held bare credential ids with no public key. Nothing in it can be verified.
DELETE FROM cluster_settings WHERE key = 'user_passkeys';

-- +goose Down
DROP TABLE IF EXISTS user_passkeys;

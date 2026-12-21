-- +goose Up
-- A cluster that ran the 2026-12-20 redesign build recorded version 18 for a different
-- migration, so 00018_user_avatars never ran there and uploads failed with a 500. The same
-- statement again, harmless where the table exists already.
CREATE TABLE IF NOT EXISTS user_avatars (
    user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    content_type TEXT NOT NULL,
    data BLOB NOT NULL,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
SELECT 1;

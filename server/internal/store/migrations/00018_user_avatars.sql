-- +goose Up
-- Uploaded profile pictures, one row per user. The image is a re-encoded JPEG small enough to
-- live in the database, so it travels with snapshots and needs no volume. Kept apart from users
-- so the blob never rides along with every user query.
CREATE TABLE IF NOT EXISTS user_avatars (
    user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    content_type TEXT NOT NULL,
    data BLOB NOT NULL,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE IF EXISTS user_avatars;

package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
)

// SystemDatabaseResponse is the on-disk size of the master's SQLite database.
type SystemDatabaseResponse struct {
	// Available is false when the database has no file (an in-memory database).
	Available bool `json:"available"`
	// SizeBytes is the main database file.
	SizeBytes int64 `json:"sizeBytes"`
	// WalBytes is the write-ahead log next to it, which holds recent writes not yet
	// checkpointed into the main file.
	WalBytes int64 `json:"walBytes"`
}

// databaseFileSize reports the size of the database file behind db. The path comes from
// SQLite itself, so it matches whatever DSN the server opened.
func databaseFileSize(ctx context.Context, db *sql.DB) (SystemDatabaseResponse, error) {
	var path string
	rows, err := db.QueryContext(ctx, "PRAGMA database_list")
	if err != nil {
		return SystemDatabaseResponse{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var seq int
		var name, file string
		if err := rows.Scan(&seq, &name, &file); err != nil {
			return SystemDatabaseResponse{}, err
		}
		if name == "main" {
			path = file
		}
	}
	if err := rows.Err(); err != nil {
		return SystemDatabaseResponse{}, err
	}
	if path == "" {
		return SystemDatabaseResponse{}, nil
	}

	info, err := os.Stat(path)
	if err != nil {
		return SystemDatabaseResponse{}, err
	}
	res := SystemDatabaseResponse{Available: true, SizeBytes: info.Size()}
	if wal, err := os.Stat(path + "-wal"); err == nil {
		res.WalBytes = wal.Size()
	} else if !errors.Is(err, os.ErrNotExist) {
		return SystemDatabaseResponse{}, err
	}
	return res, nil
}

// GET /api/v1/system/database
func systemDatabaseHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		res, err := databaseFileSize(r.Context(), db)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "could not read the database size")
			return
		}
		RespondJSON(w, http.StatusOK, res)
	}
}

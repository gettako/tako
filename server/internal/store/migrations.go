package store

import (
	"database/sql"
	"embed"
	"fmt"

	"context"
	"github.com/pressly/goose/v3"
	"path/filepath"
	"strconv"
	"strings"
)

// MigrationFS holds embedded SQL migration scripts for database schema evolution.
//
//go:embed migrations/*.sql
var MigrationFS embed.FS

// Migrate executes all pending Goose migrations embedded in MigrationFS.
func Migrate(db *sql.DB) error {
	goose.SetBaseFS(MigrationFS)
	if err := goose.SetDialect("sqlite3"); err != nil {
		return fmt.Errorf("failed to set goose dialect: %w", err)
	}

	if err := goose.Up(db, "migrations"); err != nil {
		return fmt.Errorf("failed to execute goose migrations: %w", err)
	}

	return nil
}

// MigrationNumber is the version a migration file name carries, "00016_x.sql" being 16.
func MigrationNumber(name string) (int, bool) {
	digits, _, found := strings.Cut(filepath.Base(name), "_")
	if !found || !strings.HasSuffix(name, ".sql") {
		return 0, false
	}
	n, err := strconv.Atoi(digits)
	return n, err == nil && n > 0
}

// NewestMigration is the highest version among migration file names.
func NewestMigration(names []string) int {
	newest := 0
	for _, name := range names {
		if n, ok := MigrationNumber(name); ok && n > newest {
			newest = n
		}
	}
	return newest
}

// SchemaVersion is the newest migration this build carries, the schema it expects.
func SchemaVersion() int {
	entries, err := MigrationFS.ReadDir("migrations")
	if err != nil {
		return 0
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return NewestMigration(names)
}

// CurrentSchema is the newest migration applied to db, which can be ahead of this build's
// SchemaVersion after a move back to an older release.
func CurrentSchema(ctx context.Context, db *sql.DB) (int, error) {
	var v sql.NullInt64
	err := db.QueryRowContext(ctx, `SELECT MAX(version_id) FROM goose_db_version WHERE is_applied = 1`).Scan(&v)
	return int(v.Int64), err
}

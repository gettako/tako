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

// MigrationFS holds the schema: one file per table from 42 on, then every later change.
//
//go:embed migrations/*.sql
var MigrationFS embed.FS

// LegacyFS holds migrations 1 to 41 as they shipped. They only bring a database made before
// the schema was rewritten per table up to 41; nothing is added to them.
//
//go:embed migrations_legacy/*.sql
var LegacyFS embed.FS

// The schema was rewritten as one file per table. Migrations 1 to 41 are the old history, kept
// in LegacyFS; 42 to 77 create the same schema table by table; later changes follow from 78.
const (
	legacyNewest  = 41
	baselineFirst = 42
	baselineLast  = 77
)

// Migrate brings db to this build's schema. A new database gets the tables from the per-table
// files. One made before them is first brought to 41 with the old migrations, which leaves it
// with the same schema, so 42 to 77 are recorded without being run. Either way 1 to 41 are
// recorded too, so an older Tako sees the schema it knows.
func Migrate(db *sql.DB) error {
	if err := goose.SetDialect("sqlite3"); err != nil {
		return fmt.Errorf("failed to set goose dialect: %w", err)
	}
	goose.SetBaseFS(MigrationFS)
	if _, err := goose.EnsureDBVersion(db); err != nil {
		return fmt.Errorf("failed to read the schema version: %w", err)
	}
	current, err := CurrentSchema(context.Background(), db)
	if err != nil {
		return fmt.Errorf("failed to read the schema version: %w", err)
	}
	if current > 0 && current <= legacyNewest {
		if err := MigrateLegacyTo(db, legacyNewest); err != nil {
			return err
		}
		if err := recordApplied(db, baselineFirst, baselineLast); err != nil {
			return err
		}
	}
	goose.SetBaseFS(MigrationFS)
	if err := goose.Up(db, "migrations"); err != nil {
		return fmt.Errorf("failed to execute goose migrations: %w", err)
	}
	return recordApplied(db, 1, legacyNewest)
}

// MigrateLegacyTo runs the old migrations up to version, as an older Tako would have. Tests use
// it to build a database from before a change.
func MigrateLegacyTo(db *sql.DB, version int64) error {
	if err := goose.SetDialect("sqlite3"); err != nil {
		return fmt.Errorf("failed to set goose dialect: %w", err)
	}
	goose.SetBaseFS(LegacyFS)
	defer goose.SetBaseFS(MigrationFS)
	if err := goose.UpTo(db, "migrations_legacy", version); err != nil {
		return fmt.Errorf("failed to execute the migrations before 42: %w", err)
	}
	return nil
}

// recordApplied marks the versions from first to last as applied where they are not yet. Goose
// takes the last row as the current version, so when the rows added are older than the newest
// applied one, that one is written again after them, in the same transaction.
func recordApplied(db *sql.DB, first, last int64) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for v := first; v <= last; v++ {
		if _, err := tx.Exec(`INSERT INTO goose_db_version (version_id, is_applied)
			SELECT ?1, 1 WHERE NOT EXISTS (SELECT 1 FROM goose_db_version WHERE version_id = ?1 AND is_applied = 1)`, v); err != nil {
			return fmt.Errorf("failed to record migration %d: %w", v, err)
		}
	}
	var latest, newest int64
	if err := tx.QueryRow(`SELECT version_id FROM goose_db_version ORDER BY id DESC LIMIT 1`).Scan(&latest); err != nil {
		return err
	}
	if err := tx.QueryRow(`SELECT MAX(version_id) FROM goose_db_version WHERE is_applied = 1`).Scan(&newest); err != nil {
		return err
	}
	if latest != newest {
		if _, err := tx.Exec(`INSERT INTO goose_db_version (version_id, is_applied) VALUES (?, 1)`, newest); err != nil {
			return fmt.Errorf("failed to record migration %d: %w", newest, err)
		}
	}
	return tx.Commit()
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

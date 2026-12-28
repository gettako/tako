package store

import (
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
)

var (
	sqlComment  = regexp.MustCompile(`--[^\n]*`)
	ifNotExists = regexp.MustCompile(`(?i)\bif not exists\s+`)
	spaces      = regexp.MustCompile(`\s+`)
	aroundPunct = regexp.MustCompile(`\s*([(),])\s*`)
)

// schemaOf is every table and index of db, with comments, spacing and IF NOT EXISTS removed.
func schemaOf(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	rows, err := db.Query(`SELECT type, name, tbl_name, COALESCE(sql, '') FROM sqlite_master
		WHERE name NOT LIKE 'sqlite_%' AND name <> 'goose_db_version'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var typ, name, table, q string
		if err := rows.Scan(&typ, &name, &table, &q); err != nil {
			t.Fatal(err)
		}
		q = sqlComment.ReplaceAllString(q, "")
		q = ifNotExists.ReplaceAllString(q, "")
		q = aroundPunct.ReplaceAllString(spaces.ReplaceAllString(q, " "), "$1")
		out[typ+" "+name+" on "+table] = strings.TrimSpace(q)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func sameSchema(t *testing.T, got, want map[string]string) {
	t.Helper()
	keys := map[string]bool{}
	for k := range got {
		keys[k] = true
	}
	for k := range want {
		keys[k] = true
	}
	var names []string
	for k := range keys {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		if got[k] != want[k] {
			t.Errorf("%s:\n got  %s\n want %s", k, got[k], want[k])
		}
	}
}

func openMemory(t *testing.T) *sql.DB {
	t.Helper()
	db, err := OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// applied is every version goose_db_version holds as applied, and the one goose takes as current.
func applied(t *testing.T, db *sql.DB) ([]int64, int64) {
	t.Helper()
	rows, err := db.Query(`SELECT DISTINCT version_id FROM goose_db_version WHERE is_applied = 1 AND version_id > 0 ORDER BY version_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var vs []int64
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		vs = append(vs, v)
	}
	current, err := goose.EnsureDBVersion(db)
	if err != nil {
		t.Fatal(err)
	}
	return vs, current
}

func wantEveryVersion(t *testing.T, db *sql.DB) {
	t.Helper()
	vs, current := applied(t, db)
	newest := int64(SchemaVersion())
	if int64(len(vs)) != newest || vs[0] != 1 || vs[len(vs)-1] != newest {
		t.Fatalf("applied versions %v, want 1 to %d", vs, newest)
	}
	if current != newest {
		t.Fatalf("goose takes %d as current, want %d", current, newest)
	}
}

// The tables written one per file are exactly what the old migrations left.
func TestPerTableSchemaIsTheLegacySchema(t *testing.T) {
	fresh := openMemory(t)
	if err := goose.SetDialect("sqlite3"); err != nil {
		t.Fatal(err)
	}
	goose.SetBaseFS(MigrationFS)
	// Later migrations change the schema on purpose.
	if err := goose.UpTo(fresh, "migrations", baselineLast); err != nil {
		t.Fatal(err)
	}
	legacy := openMemory(t)
	if err := MigrateLegacyTo(legacy, legacyNewest); err != nil {
		t.Fatal(err)
	}
	sameSchema(t, schemaOf(t, fresh), schemaOf(t, legacy))
}

// A database from any older release ends with the same schema and versions as a new one.
func TestOlderDatabasesReachTheSameSchema(t *testing.T) {
	fresh := openMemory(t)
	if err := Migrate(fresh); err != nil {
		t.Fatal(err)
	}
	want := schemaOf(t, fresh)
	wantEveryVersion(t, fresh)
	for _, from := range []int64{1, 20, 29, 35, 40, 41} {
		t.Run(fmt.Sprint(from), func(t *testing.T) {
			db := openMemory(t)
			if err := MigrateLegacyTo(db, from); err != nil {
				t.Fatal(err)
			}
			if err := Migrate(db); err != nil {
				t.Fatal(err)
			}
			sameSchema(t, schemaOf(t, db), want)
			wantEveryVersion(t, db)
			if err := Migrate(db); err != nil {
				t.Fatalf("second start: %v", err)
			}
			wantEveryVersion(t, db)
		})
	}
}

// Rows of a cluster that upgrades stay where they were.
func TestUpgradeKeepsTheData(t *testing.T) {
	db := openMemory(t)
	if err := MigrateLegacyTo(db, legacyNewest); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'Shop', 'shop')`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	var name string
	if err := db.QueryRow(`SELECT name FROM projects WHERE id = 'p'`).Scan(&name); err != nil || name != "Shop" {
		t.Fatalf("project = %q, %v", name, err)
	}
}

// After a move back to a release from before the per-table files, its migrations find nothing
// to do on a database made by this one.
func TestAnOlderTakoAcceptsANewDatabase(t *testing.T) {
	db := openMemory(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	before := schemaOf(t, db)
	if err := MigrateLegacyTo(db, legacyNewest); err != nil {
		t.Fatal(err)
	}
	goose.SetBaseFS(LegacyFS)
	defer goose.SetBaseFS(MigrationFS)
	if err := goose.Up(db, "migrations_legacy"); err != nil {
		t.Fatal(err)
	}
	sameSchema(t, schemaOf(t, db), before)
}

// 42 to 77 hold one table each, named as the file is.
func TestEachBaselineFileIsOneTable(t *testing.T) {
	entries, err := MigrationFS.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	create := regexp.MustCompile(`(?i)\bcreate table\s+(\w+)`)
	seen := 0
	for _, e := range entries {
		n, ok := MigrationNumber(e.Name())
		if !ok || n < baselineFirst || n > baselineLast {
			continue
		}
		seen++
		raw, err := MigrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		tables := create.FindAllStringSubmatch(string(raw), -1)
		want := strings.TrimSuffix(e.Name()[6:], ".sql")
		if len(tables) != 1 || tables[0][1] != want {
			t.Errorf("%s creates %v, want only %s", e.Name(), tables, want)
		}
	}
	if seen != baselineLast-baselineFirst+1 {
		t.Fatalf("%d baseline files, want %d", seen, baselineLast-baselineFirst+1)
	}
}

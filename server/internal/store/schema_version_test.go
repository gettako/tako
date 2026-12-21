package store

import (
	"context"
	"github.com/pressly/goose/v3"
	"testing"
)

func TestMigrationNumbers(t *testing.T) {
	cases := map[string]int{"00016_service_domain_internal_path.sql": 16, "migrations/00003_x.sql": 3, "00100_y.sql": 100}
	for name, want := range cases {
		if got, ok := MigrationNumber(name); !ok || got != want {
			t.Errorf("%s -> %d %v, want %d", name, got, ok, want)
		}
	}
	for _, bad := range []string{"README.md", "abc_x.sql", "00000_x.sql", "0001.sql", "00001_x.txt"} {
		if _, ok := MigrationNumber(bad); ok {
			t.Errorf("%q is not a migration", bad)
		}
	}
	if got := NewestMigration([]string{"00002_a.sql", "00010_b.sql", "notes.md", "00009_c.sql"}); got != 10 {
		t.Errorf("newest = %d", got)
	}
}

func TestSchemaVersionIsWhatMigrateApplies(t *testing.T) {
	db, err := OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	got, err := CurrentSchema(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if want := SchemaVersion(); got != want || want < 16 {
		t.Fatalf("applied schema %d, embedded %d", got, want)
	}
}

// A cluster whose version 18 was a different migration must still get user_avatars.
func TestAvatarTableExistsWhenVersion18WasSomethingElse(t *testing.T) {
	db, err := OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	goose.SetBaseFS(MigrationFS)
	if err := goose.SetDialect("sqlite3"); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpTo(db, "migrations", 17); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO goose_db_version (version_id, is_applied) VALUES (18, 1)`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`SELECT user_id, content_type, data FROM user_avatars LIMIT 1`); err != nil {
		t.Fatalf("user_avatars is missing: %v", err)
	}
}

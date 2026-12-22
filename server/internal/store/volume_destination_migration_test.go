package store

import (
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
)

// Plans without a bucket used to upload to the default one, so the migration writes that down.
func TestVolumePlansKeepTheBucketTheyUploadedTo(t *testing.T) {
	for name, c := range map[string]struct{ setting, want string }{
		"default":   {`[{"id":"a"},{"id":"b","isDefault":true}]`, "b"},
		"first":     {`[{"id":"a"},{"id":"b"}]`, "a"},
		"none":      {`[]`, ""},
		"not json":  {`broken`, ""},
		"no bucket": {``, ""},
	} {
		t.Run(name, func(t *testing.T) {
			database, err := OpenDB(filepath.Join(t.TempDir(), "tako.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			if err := Migrate(database); err != nil {
				t.Fatal(err)
			}
			if err := goose.DownTo(database, "migrations", 29); err != nil {
				t.Fatal(err)
			}
			for _, q := range []string{
				`PRAGMA foreign_keys = OFF`,
				`INSERT INTO service_volume_backup_configs (id, service_id, volume_source, volume_target, destination_bucket_id) VALUES ('empty', 's', 'v', '/v', ''), ('set', 's', 'v', '/v', 'x')`,
			} {
				if _, err := database.Exec(q); err != nil {
					t.Fatal(err)
				}
			}
			if c.setting != "" {
				if _, err := database.Exec(`INSERT INTO cluster_settings (key, value) VALUES ('s3_buckets', ?), ('other', '"x"')`, c.setting); err != nil {
					t.Fatal(err)
				}
			}
			if err := Migrate(database); err != nil {
				t.Fatal(err)
			}
			for id, want := range map[string]string{"empty": c.want, "set": "x"} {
				var got string
				if err := database.QueryRow(`SELECT destination_bucket_id FROM service_volume_backup_configs WHERE id = ?`, id).Scan(&got); err != nil || got != want {
					t.Errorf("%s = %q, %v; want %q", id, got, err, want)
				}
			}
		})
	}
}

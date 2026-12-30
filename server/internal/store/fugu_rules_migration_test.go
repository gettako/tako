package store

import (
	"testing"

	"github.com/pressly/goose/v3"
)

// The addresses that a service never checked were a setting, and must still be let in.
func TestAllowedAddressesBecomeRules(t *testing.T) {
	database := openMemory(t)
	if err := goose.SetDialect("sqlite3"); err != nil {
		t.Fatal(err)
	}
	goose.SetBaseFS(MigrationFS)
	if err := goose.UpTo(database, "migrations", 86); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`PRAGMA foreign_keys = OFF`,
		`INSERT INTO services (id, project_id, name, slug, type, node_id) VALUES ('none', 'p', 'None', 'none', 'app', 'n'), ('old', 'p', 'Old', 'old', 'app', 'n'), ('a', 'p', 'Shop', 'shop', 'app', 'n'), ('b', 'q', 'Shop', 'shop-2', 'app', 'n'), ('c', 'p', 'Blog', 'blog', 'app', 'n')`,
		`INSERT INTO service_fugu (service_id, settings) VALUES ('none', '{"mode":"off","allow":[]}'), ('old', '{"mode":"off"}'),
			('a', '{"mode":"block","allow":["192.0.2.7/32","2001:db8::/64"]}'), ('b', '{"allow":["192.0.2.8/32"]}'), ('c', '{"allow":["192.0.2.9/32"]}')`,
	} {
		if _, err := database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := goose.Up(database, "migrations"); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := database.QueryRow(`SELECT group_concat(service_id || r.name || r.conditions || f.settings, ' ') FROM
		(SELECT * FROM fugu_rules WHERE action = 'allow' AND enabled ORDER BY position) r JOIN service_fugu f USING (service_id)`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	want := `cAllowed addresses[[{"field":"ip","is":"in","value":"192.0.2.9/32"}]]{} ` +
		`aAllowed addresses[[{"field":"ip","is":"in","value":"192.0.2.7/32"}],[{"field":"ip","is":"in","value":"2001:db8::/64"}]]{"mode":"block"} ` +
		`bAllowed addresses[[{"field":"ip","is":"in","value":"192.0.2.8/32"}]]{}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

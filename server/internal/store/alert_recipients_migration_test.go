package store

import (
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
)

// What was sent before recipients were stored is not sent again, and its end still is.
func TestAlertsSentBeforeTheUpgradeCountAsTold(t *testing.T) {
	database, err := OpenDB(filepath.Join(t.TempDir(), "tako.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := Migrate(database); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownTo(database, "migrations", 31); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`PRAGMA foreign_keys = OFF`,
		`INSERT INTO alert_states (rule, target, target_name, firing, notified) VALUES ('node_disk', 'sent', 'a', 1, 1), ('node_disk', 'waiting', 'b', 1, 0)`,
		`INSERT INTO domain_certificates (domain, service_id, checked_at, notified) VALUES ('sent', 's', '', 'expiring'), ('waiting', 's', '', '')`,
	} {
		if _, err := database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(database); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{`SELECT told FROM alert_states WHERE target = ?`, `SELECT told FROM domain_certificates WHERE domain = ?`} {
		for key, want := range map[string]string{"sent": "Discord,Slack,Telegram", "waiting": ""} {
			var got string
			if err := database.QueryRow(query, key).Scan(&got); err != nil || got != want {
				t.Errorf("%s %s = %q, %v; want %q", query, key, got, err, want)
			}
		}
	}
}

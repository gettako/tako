package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

// #541: the console can only warn about ports that the API names.
func TestServiceNamesItsOpenPorts(t *testing.T) {
	rig := newSnapshotRig(t)
	id := rig.service("").ID
	if _, err := rig.orch.DB().Exec(`UPDATE services SET type = 'compose', compose_file = 'services: {web: {ports: ["8080:80"]}, db: {ports: ["5432:5432"]}}' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	open := func() []string {
		t.Helper()
		code, body := rig.request(http.MethodGet, "/api/v1/services/"+id, "")
		var got struct{ OpenPorts []string }
		if err := json.Unmarshal([]byte(body), &got); err != nil || code != http.StatusOK {
			t.Fatalf("%d %s", code, body)
		}
		return got.OpenPorts
	}
	if got := open(); len(got) != 0 {
		t.Errorf("without a domain: %q", got)
	}
	if _, err := rig.orch.DB().Exec(`INSERT INTO service_domains (id, service_id, domain, target_service) VALUES ('d', ?, 'a.example.com', 'web')`, id); err != nil {
		t.Fatal(err)
	}
	if got := open(); !slices.Equal(got, []string{"8080"}) {
		t.Errorf("open ports = %q, want only the one of web", got)
	}
}

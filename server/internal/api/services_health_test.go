package api

import (
	"encoding/json"
	"testing"
	"time"
)

func TestServiceHealthHistoryAPI(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, type, image, status) VALUES ('s', 'p', 'n1', 'web', 'web', 'image', 'nginx:1', 'healthy')`)
	get := func() (h ServiceHealthHistory) {
		rec := rig.request("GET", "/services/s/health-history", "")
		if err := json.Unmarshal(rec.Body.Bytes(), &h); rec.Code != 200 || err != nil {
			t.Fatalf("history = %d %s", rec.Code, rec.Body)
		}
		return h
	}
	if h := get(); h.Changes == nil || len(h.Changes) != 0 || h.Uptime24h != nil || h.Uptime7d != nil {
		t.Errorf("a new service = %+v", h)
	}
	ago := func(d time.Duration) int64 { return time.Now().Add(-d).UnixMilli() }
	rig.exec(`INSERT INTO service_health (service_id, state, detail, at) VALUES ('s', 'running', '', ?), ('s', 'down', 'Node n1 is offline', ?), ('s', 'running', '', ?)`,
		ago(8*24*time.Hour), ago(3*24*time.Hour), ago(2*24*time.Hour))
	h := get()
	if len(h.Changes) != 3 || h.Changes[1].Detail != "Node n1 is offline" || h.Uptime24h == nil || *h.Uptime24h != 100 || h.Uptime7d == nil || *h.Uptime7d < 85.7 || *h.Uptime7d > 85.72 {
		t.Errorf("history = %+v", h)
	}
	if rec := rig.request("GET", "/services/nope/health-history", ""); rec.Code != 404 {
		t.Errorf("unknown service = %d", rec.Code)
	}
}

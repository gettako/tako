package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestDrainNodeAPI(t *testing.T) {
	rig := newAlertRig(t)
	old := lookupDomainIPs
	defer func() { lookupDomainIPs = old }()
	lookupDomainIPs = func(context.Context, string) ([]net.IP, error) { return []net.IP{net.ParseIP("10.0.0.1")}, nil }
	rig.exec(`INSERT INTO nodes (id, name, ip_address, public_ip, status, ingress_status) VALUES ('n2', 'beta', '10.0.0.2', '10.0.0.2', 'online', 'active')`)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, type, image, status) VALUES
		('s', 'p', 'n1', 'web', 'web', 'image', 'nginx:1', 'healthy'), ('db', 'p', 'n1', 'main-db', 'main-db', 'database', 'postgres:17', 'healthy')`)
	rig.exec(`INSERT INTO service_domains (id, service_id, domain, is_primary) VALUES ('d', 's', 'web.test', 1), ('e', 'db', 'db.test', 1)`)
	rig.orch.RegisterAgentSession("n1", make(chan *takov1.MasterTask, 16))
	rig.orch.RegisterAgentSession("n2", make(chan *takov1.MasterTask, 16))
	node := func() (n NodeResponse) {
		rec := rig.request("GET", "/nodes/n1", "")
		if err := json.Unmarshal(rec.Body.Bytes(), &n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	var preview DrainPreview
	rec := rig.request("GET", "/nodes/n1/drain/preview?targetNodeId=n2", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); rec.Code != 200 || err != nil {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body)
	}
	reasons := map[string]int{}
	for _, s := range preview.Services {
		reasons[s.ID] = len(s.Blockers)
	}
	if len(reasons) != 2 || reasons["s"] != 0 || reasons["db"] != 1 {
		t.Errorf("services = %+v", preview.Services)
	}
	if len(preview.Domains) != 1 || preview.Domains[0].Domain != "web.test" || preview.Domains[0].DNS.Status != "resolves_elsewhere" {
		t.Errorf("domains = %+v", preview.Domains)
	}
	if node().Draining {
		t.Error("a preview changed the node")
	}

	for body, want := range map[string]int{`{"targetNodeId":"n1"}`: 400, `{"targetNodeId":"nope"}`: 404, `{`: 400} {
		if rec := rig.request("POST", "/nodes/n1/drain", body); rec.Code != want {
			t.Errorf("%s = %d, want %d", body, rec.Code, want)
		}
	}
	if node().Draining {
		t.Error("a refused drain changed the node")
	}

	// The database that stays does not hold up the rest.
	rec = rig.request("POST", "/nodes/n1/drain", `{"targetNodeId":"n2"}`)
	var out struct{ Services []DrainService }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusAccepted || err != nil || len(out.Services) != 2 {
		t.Fatalf("drain = %d %s", rec.Code, rec.Body)
	}
	for _, s := range out.Services {
		if moves := s.ID == "s"; moves != (s.DeploymentID != "") || moves != (len(s.Blockers) == 0) {
			t.Errorf("service = %+v", s)
		}
	}
	if n := node(); !n.Draining || n.Drained {
		t.Errorf("node = %+v", n)
	}
	if rec := rig.request("POST", "/services/db/deploy", `{}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "being drained") {
		t.Errorf("deploy = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("DELETE", "/nodes/n1/drain", ""); rec.Code != http.StatusNoContent || node().Draining {
		t.Errorf("undrain = %d", rec.Code)
	}
}

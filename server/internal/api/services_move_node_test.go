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

func TestMoveNodeAPI(t *testing.T) {
	rig := newAlertRig(t)
	old := lookupDomainIPs
	defer func() { lookupDomainIPs = old }()
	lookupDomainIPs = func(context.Context, string) ([]net.IP, error) { return []net.IP{net.ParseIP("10.0.0.1")}, nil }
	rig.exec(`INSERT INTO nodes (id, name, ip_address, public_ip, status, ingress_status) VALUES ('n2', 'beta', '10.0.0.2', '10.0.0.2', 'online', 'active')`)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, type, image, status) VALUES ('s', 'p', 'n1', 'web', 'web', 'image', 'nginx:1', 'healthy')`)
	rig.exec(`INSERT INTO service_domains (id, service_id, domain, is_primary) VALUES ('d', 's', 'web.test', 1)`)
	rig.orch.RegisterAgentSession("n1", make(chan *takov1.MasterTask, 16))
	preview := func() (p MoveNodePreview) {
		rec := rig.request("GET", "/services/s/move-node/preview?nodeId=n2", "")
		if err := json.Unmarshal(rec.Body.Bytes(), &p); rec.Code != 200 || err != nil {
			t.Fatalf("preview = %d %s", rec.Code, rec.Body)
		}
		return p
	}

	if p := preview(); len(p.Blockers) != 1 || !strings.Contains(p.Blockers[0], "beta is offline") {
		t.Fatalf("preview = %+v", p)
	}
	if rec := rig.request("POST", "/services/s/move-node", `{"nodeId":"n2"}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "beta is offline") {
		t.Fatalf("blocked move = %d %s", rec.Code, rec.Body)
	}

	tasks := make(chan *takov1.MasterTask, 16)
	rig.orch.RegisterAgentSession("n2", tasks)
	p := preview()
	if len(p.Blockers) != 0 || len(p.Domains) != 1 || p.Domains[0].DNS.Status != "resolves_elsewhere" || p.Domains[0].DNS.Record != "A web.test 10.0.0.2" {
		t.Fatalf("preview = %+v", p)
	}
	for body, want := range map[string]int{`{"nodeId":"n1"}`: 400, `{"nodeId":"nope"}`: 404, `{`: 400} {
		if rec := rig.request("POST", "/services/s/move-node", body); rec.Code != want {
			t.Errorf("%s = %d, want %d", body, rec.Code, want)
		}
	}
	if rec := rig.request("POST", "/services/s/move-node", `{"nodeId":"n2"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("move = %d %s", rec.Code, rec.Body)
	}
	for task := range tasks {
		if d := task.GetDeploy(); d != nil {
			if d.GetServiceName() != "web" || !strings.Contains(strings.Join(d.GetDomains(), " "), "web.test") {
				t.Fatalf("deploy = %v", d)
			}
			break
		}
	}
}

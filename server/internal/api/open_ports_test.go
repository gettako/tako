package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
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

func TestRepositoryComposeOpenPortsFollowTheTargetOnItsNode(t *testing.T) {
	rig := newSnapshotRig(t)
	id := rig.service("").ID
	rig.exec(`UPDATE services SET type = 'compose', repository = 'https://example.com/shop.git', compose_file = '' WHERE id = ?`, id)
	rig.exec(`INSERT INTO service_domains (id, service_id, domain, target_service) VALUES ('d', ?, 'a.example.com', 'web')`, id)
	ctx := context.Background()
	if _, err := rig.orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "node-other", Name: "other", Status: "online"}); err != nil {
		t.Fatal(err)
	}
	heartbeat := func(node string, containers ...*takov1.ContainerTelemetry) {
		t.Helper()
		if _, err := rig.orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: node, Containers: containers}); err != nil {
			t.Fatal(err)
		}
	}
	report := func(service, state string, ports ...string) *takov1.ContainerTelemetry {
		return &takov1.ContainerTelemetry{
			Name: "tako-app-store-" + service + "-1", ServiceSlug: "store", ComposeService: service,
			State: state, PublishedPorts: ports,
		}
	}
	heartbeat("node-b", report("web", "running",
		"0.0.0.0:18080->80/tcp", "[::]:18080->80/tcp", "127.0.0.1:18081->80/tcp",
		"[::ffff:127.0.0.1]:18082->80/tcp", "0.0.0.0:18083->80/udp",
	), report("db", "running", "0.0.0.0:15432->5432/tcp"))
	heartbeat("node-other", report("web", "running", "0.0.0.0:19080->80/tcp"))
	type response struct {
		ID        string
		OpenPorts []string
	}
	for _, path := range []string{"/api/v1/services/" + id, "/api/v1/services"} {
		code, body := rig.request(http.MethodGet, path, "")
		var list []response
		if path != "/api/v1/services" {
			body = "[" + body + "]"
		}
		if err := json.Unmarshal([]byte(body), &list); err != nil || code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, code, body)
		}
		found := false
		for _, got := range list {
			if got.ID != id {
				continue
			}
			found = true
			if !slices.Equal(got.OpenPorts, []string{"18080"}) {
				t.Errorf("%s: open ports = %q, want only the web binding on node-b", path, got.OpenPorts)
			}
		}
		if !found {
			t.Errorf("%s: service %s was missing", path, id)
		}
	}
	rig.exec(`UPDATE service_domains SET target_service = '' WHERE id = 'd'`)
	web := report("web", "running", "0.0.0.0:18080->80/tcp")
	web.ComposeRouteDomains = []string{"a.example.com"}
	dbContainer := report("db", "running", "0.0.0.0:15432->5432/tcp")
	dbContainer.ComposeRouteDomains = []string{"preview.example.com"}
	heartbeat("node-b", web, dbContainer)
	code, body := rig.request(http.MethodGet, "/api/v1/services/"+id, "")
	var automatic response
	if err := json.Unmarshal([]byte(body), &automatic); err != nil || code != http.StatusOK ||
		!slices.Equal(automatic.OpenPorts, []string{"18080"}) {
		t.Fatalf("automatic target ports = %v (%d, %v)", automatic.OpenPorts, code, err)
	}

	heartbeat("node-b")
	code, body = rig.request(http.MethodGet, "/api/v1/services/"+id, "")
	var stopped response
	if err := json.Unmarshal([]byte(body), &stopped); err != nil || code != http.StatusOK || len(stopped.OpenPorts) != 0 {
		t.Fatalf("old or cross-node binding was kept after an empty heartbeat: %d %s", code, body)
	}
}

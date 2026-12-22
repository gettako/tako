package orchestrator

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// #272: a deploy and a route sync must both carry what each domain was set to.
func TestDeployAndRouteSyncCarryTheSettingsOfEachDomain(t *testing.T) {
	rig := newMoveRig(t)
	rig.exec(`UPDATE services SET ports = '[8080]' WHERE id = 's'`)
	rig.exec(`INSERT INTO service_domains (id, service_id, domain, ssl, port, path) VALUES
		('d2', 's', 'admin.test', 1, 9090, '/'), ('d3', 's', 'plain.test', 0, 8080, '/'), ('d4', 's', 'api.test', 1, 7070, '/v1')`)
	tasks := make(chan *takov1.MasterTask, 16)
	rig.orch.RegisterAgentSession("a", tasks)
	next := func() *takov1.MasterTask {
		select {
		case task := <-tasks:
			return task
		case <-time.After(5 * time.Second):
			t.Fatal("the agent got no task")
			return nil
		}
	}
	want := map[string]HostRoute{"admin.test": {Port: 9090}, "plain.test": {Plain: true}}

	go func() { _ = rig.orch.SyncServiceRoutes(context.Background(), "s") }()
	var sync ServiceRouteSyncPayload
	if err := json.Unmarshal([]byte(strings.TrimPrefix(next().GetContainerAction().GetAction(), "sync-routes:")), &sync); err != nil {
		t.Fatal(err)
	}
	if sync.TargetPort != 8080 || !sync.EnableTLS || !reflect.DeepEqual(sync.Hosts, want) {
		t.Errorf("sync = %+v", sync)
	}
	if len(sync.PathRoutes) != 1 || sync.PathRoutes[0].Port != 7070 {
		t.Errorf("sync path routes = %+v", sync.PathRoutes)
	}

	if _, err := rig.orch.TriggerDeploy(context.Background(), "s"); err != nil {
		t.Fatal(err)
	}
	dep := next().GetDeploy()
	var hosts map[string]HostRoute
	if err := json.Unmarshal([]byte(dep.GetEnvVars()["_TAKO_HOST_ROUTES"]), &hosts); err != nil || !reflect.DeepEqual(hosts, want) {
		t.Errorf("deploy hosts = %v, %v", hosts, err)
	}
	if raw := dep.GetEnvVars()["_TAKO_PATH_ROUTES"]; !strings.Contains(raw, `"port":7070`) {
		t.Errorf("deploy path routes = %s", raw)
	}
}

// Domains were stored with port 80, or 443 from the console, while the port was ignored. Services
// that work today must not move to a port nobody listens on.
func TestDefaultDomainPortsFollowTheService(t *testing.T) {
	for _, c := range []struct {
		ports string
		port  int64
		want  int
	}{
		{"[8080]", 80, 0},
		{"[8080]", 443, 0},
		{"[8080]", 0, 0},
		{"[8080]", 8080, 0},
		{"[8080]", 9090, 9090},
		{"[8080,80]", 80, 80},
		{"[]", 80, 0},
		{"", 443, 0},
		{"[]", 3000, 3000},
	} {
		srv := db.Service{Slug: "web", Ports: c.ports}
		_, _, hosts := routesOf(srv, []db.ServiceDomain{{Domain: "a.test", Port: c.port, Ssl: 1, IsPrimary: 1}})
		if hosts["a.test"].Port != c.want {
			t.Errorf("ports %s, domain port %d = %d, want %d", c.ports, c.port, hosts["a.test"].Port, c.want)
		}
	}
}

func TestComposeRouteMarksDomainsWithoutSSL(t *testing.T) {
	doms := []db.ServiceDomain{
		{Domain: "secure.test", Port: 3000, Ssl: 1, TargetService: "app", IsPrimary: 1},
		{Domain: "plain.test", Port: 3000, TargetService: "app"},
	}
	routes, err := BuildComposeRoutes(db.Service{ComposeFile: testStack}, doms, nil)
	if err != nil || len(routes) != 1 {
		t.Fatalf("%+v, %v", routes, err)
	}
	if want := map[string]HostRoute{"plain.test": {Plain: true}}; !routes[0].EnableTLS || !reflect.DeepEqual(routes[0].Hosts, want) {
		t.Errorf("route = %+v", routes[0])
	}
}

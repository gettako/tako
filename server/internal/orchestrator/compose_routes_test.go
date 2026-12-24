package orchestrator

import (
	"reflect"
	"strings"
	"testing"

	"gettako.dev/tako/internal/store/db"
)

const testStack = "services:\n  app:\n    expose: ['3000']\n  pgbouncer:\n    ports: ['6432:6432/tcp', {target: 5432}]\n"

func TestComposeServicePorts(t *testing.T) {
	got, err := ComposeServicePorts(testStack)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]int{"app": {3000}, "pgbouncer": {5432, 6432}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestResolveDomainTarget(t *testing.T) {
	compose := db.Service{ComposeFile: testStack}
	single := db.Service{ComposeFile: "services:\n  web:\n    image: x\n"}
	cases := []struct {
		name    string
		srv     db.Service
		target  string
		want    string
		wantErr string
	}{
		{"valid", compose, "app", "app", ""},
		{"missing on multi-service", compose, "", "", "targetService is required"},
		{"unknown", compose, "ghost", "", `"ghost" not found`},
		{"single-service default", single, "", "web", ""},
		{"non-compose no target", db.Service{}, "", "", ""},
		{"non-compose with target", db.Service{}, "app", "", "only applies to Docker Compose"},
	}
	for _, c := range cases {
		got, err := ResolveDomainTarget(c.srv, c.target)
		if c.wantErr == "" && err != nil || c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)) {
			t.Fatalf("%s: err=%v want %q", c.name, err, c.wantErr)
		}
		if got != c.want {
			t.Fatalf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestBuildComposeRoutes(t *testing.T) {
	srv := db.Service{ComposeFile: testStack}
	doms := []db.ServiceDomain{
		{Domain: "siakad.example.com", Port: 3000, Ssl: 1, TargetService: "app", IsPrimary: 1},
		{Domain: "alias.example.com", Port: 3000, Ssl: 1, TargetService: "app"},
		{Domain: "db.example.com", Port: 6432, Ssl: 1, TargetService: "pgbouncer"},
		{Domain: "legacy.example.com", Port: 80, Ssl: 1},
	}
	routes, err := BuildComposeRoutes(srv, doms, []string{"stack-1-2-3-4.sslip.io"})
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 3 {
		t.Fatalf("want 3 routes (app:3000, pgbouncer:6432, legacy), got %+v", routes)
	}
	if !reflect.DeepEqual(routes[0].Domains, []string{"siakad.example.com", "alias.example.com", "stack-1-2-3-4.sslip.io"}) {
		t.Fatalf("preview domain must follow the primary route: %+v", routes[0])
	}
	if routes[2].TargetService != "" || routes[2].TargetPort != 80 {
		t.Fatalf("legacy domain keeps empty target: %+v", routes[2])
	}

	if r, err := BuildComposeRoutes(db.Service{}, doms, nil); r != nil || err != nil {
		t.Fatalf("non-compose must keep the legacy payload, got %v %v", r, err)
	}

	stale := []db.ServiceDomain{{Domain: "x.example.com", Port: 80, TargetService: "removed"}}
	if _, err := BuildComposeRoutes(srv, stale, nil); err == nil || !strings.Contains(err.Error(), "removed") {
		t.Fatalf("target missing from compose must error, got %v", err)
	}
}

// #401: with the compose file only in the repository, the chosen service and port still reach the
// agent, and a domain without one goes to the App Port instead of 80.
func TestComposeRoutesWithTheFileInTheRepository(t *testing.T) {
	league := db.Service{Type: "docker-compose", Repository: "https://github.com/acme/league", Ports: "[8000]"}
	if got, err := ResolveDomainTarget(league, "app"); got != "app" || err != nil {
		t.Errorf("target = %q, %v", got, err)
	}
	if got, err := ResolveDomainTarget(league, ""); got != "" || err != nil {
		t.Errorf("no target = %q, %v", got, err)
	}
	if _, err := ResolveDomainTarget(league, "../app"); err == nil {
		t.Error("a target that is no service name was accepted")
	}
	routes, err := BuildComposeRoutes(league, []db.ServiceDomain{
		{Domain: "league.example.com", Port: 80, Ssl: 1, IsPrimary: 1},
		{Domain: "web.example.com", Port: 80, Ssl: 1, TargetService: "app"},
		{Domain: "admin.example.com", Port: 9000, TargetService: "admin"},
	}, []string{"league-10-0-0-1.sslip.io"})
	if err != nil {
		t.Fatal(err)
	}
	want := []ComposeRoute{
		{TargetPort: 8000, Domains: []string{"league.example.com", "league-10-0-0-1.sslip.io"}, EnableTLS: true},
		{TargetService: "app", TargetPort: 80, Domains: []string{"web.example.com"}, EnableTLS: true},
		{TargetService: "admin", TargetPort: 9000, Domains: []string{"admin.example.com"}, Hosts: map[string]HostRoute{"admin.example.com": {Plain: true}}},
	}
	if !reflect.DeepEqual(routes, want) {
		t.Errorf("routes = %+v\nwant     %+v", routes, want)
	}
	routes, err = BuildComposeRoutes(league, nil, []string{"league-10-0-0-1.sslip.io"})
	if err != nil || len(routes) != 1 || routes[0].TargetPort != 8000 {
		t.Errorf("routes without a domain = %+v, %v", routes, err)
	}
}

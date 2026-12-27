package deploy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/agent/internal/traefik"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/network"
)

// The stack of #401: the image of app exposes 80, the compose file says it listens on 8000.
const leagueStack = "services:\n" +
	"  app:\n    image: league\n    expose: ['8000']\n" +
	"  worker:\n    image: league\n" +
	"  mysql:\n    image: mysql\n    ports: ['127.0.0.1:3307:3306/tcp']\n"

func leagueEngine() *fakeDockerEngine {
	box := func(service string) types.Container {
		return types.Container{
			Names:           []string{"/tako-app-league-" + service + "-1"},
			State:           "running",
			Labels:          map[string]string{"com.docker.compose.project": "tako-app-league", "com.docker.compose.service": service},
			NetworkSettings: &types.SummaryNetworkSettings{Networks: map[string]*network.EndpointSettings{"league_default": {}}},
		}
	}
	eng := newFakeDockerEngine()
	eng.containers = []types.Container{box("worker"), box("mysql"), box("app")}
	return eng
}

// #401: a compose file from the repository left the domain at tako-app-league, which no container has.
func TestComposeFromRepositoryRoutesToTheServiceThatDeclaresThePort(t *testing.T) {
	dynDir := t.TempDir()
	t.Setenv("TAKO_COMPOSE_DIR", t.TempDir())
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dynDir)
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "compose.yml"), []byte(leagueStack), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "stack")

	eng := leagueEngine()
	ex := &Executor{dockerCli: eng, probeInterval: time.Millisecond, composeRunner: func(context.Context, string, []string, func(string)) error { return nil }}
	var logs strings.Builder
	deploy := func(routes string) {
		t.Helper()
		logs.Reset()
		if err := ex.ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
			DeploymentId: "dep-league", ServiceName: "league", Repository: repo, Branch: "main",
			EnvVars: map[string]string{"_TAKO_COMPOSE_FROM_GIT": "1", "_TAKO_DOMAIN_ROUTES": routes},
		}, func(c *takov1.DeployLogChunk) { logs.WriteString(c.Message + "\n") }); err != nil {
			t.Fatal(err)
		}
	}

	deploy(`[{"targetPort":8000,"domains":["league.example.com"],"enableTls":true},` +
		`{"targetService":"app","targetPort":8000,"domains":["www.example.com"],"hosts":{"www.example.com":{"plain":true}}}]`)
	cfg, err := os.ReadFile(filepath.Join(dynDir, "league-app-8000.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"http://tako-app-league-app-1:8000", "league.example.com", "www.example.com"} {
		if !strings.Contains(string(cfg), want) {
			t.Errorf("no %s in the route:\n%s", want, cfg)
		}
	}
	if got := strings.Join(eng.networkConnects, ","); got != "tako-network<-tako-app-league-app-1" {
		t.Errorf("network connects = %s", got)
	}

	// Nothing declares port 80: the log says so instead of leaving a silent 502.
	deploy(`[{"targetPort":80,"domains":["league.example.com"]}]`)
	if !strings.Contains(logs.String(), "declares port 80, so league.example.com may not reach one") {
		t.Errorf("no warning in the log:\n%s", logs.String())
	}
}

// #401: a domain added after the deploy gets the same route, network included.
func TestRouteComposeAfterTheDeploy(t *testing.T) {
	base, dynDir := t.TempDir(), t.TempDir()
	t.Setenv("TAKO_COMPOSE_DIR", base)
	if err := os.MkdirAll(filepath.Join(base, "tako-app-league"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "tako-app-league", "compose.yml"), []byte(leagueStack), 0o644); err != nil {
		t.Fatal(err)
	}
	eng := leagueEngine()
	ex := &Executor{dockerCli: eng}
	route := func(service string, port int) (string, error) {
		// The newest container of the stack is what an unknown target falls back to.
		err := ex.RouteCompose(context.Background(), dynDir, "league", routesFor(service, port), false, nil, traefik.RateLimit{}, []string{"tako-app-league-worker-1"}, func(string, string, bool) {})
		files, _ := filepath.Glob(filepath.Join(dynDir, "*.yml"))
		if len(files) != 1 {
			t.Fatalf("route files = %v", files)
		}
		b, _ := os.ReadFile(files[0])
		return string(b), err
	}
	for _, service := range []string{"", "app"} {
		if cfg, err := route(service, 8000); err != nil || !strings.Contains(cfg, "http://tako-app-league-app-1:8000") {
			t.Errorf("target %q: %v\n%s", service, err, cfg)
		}
	}
	if len(eng.networkConnects) != 2 {
		t.Errorf("network connects = %v", eng.networkConnects)
	}
	eng.networkConnectErr = errors.New("boom")
	if _, err := route("app", 8000); err == nil {
		t.Error("a target Traefik cannot reach was reported as routed")
	}
	// A stopped stack keeps its route as before, unless its target was chosen.
	eng.networkConnectErr, eng.containers = nil, nil
	if _, err := route("", 8000); err != nil {
		t.Error(err)
	}
	if _, err := route("app", 8000); err == nil {
		t.Error("a chosen target without a container was reported as routed")
	}
}

func routesFor(service string, port int) []traefik.ComposeRoute {
	return []traefik.ComposeRoute{{TargetService: service, TargetPort: port, Domains: []string{"league.example.com"}}}
}

func TestComposeServiceOnPort(t *testing.T) {
	for _, c := range []struct {
		name, file string
		port       int
		want       string
	}{
		{"expose", leagueStack, 8000, "app"},
		{"published", leagueStack, 3306, "mysql"},
		{"host side of a mapping", leagueStack, 3307, ""},
		{"not declared", leagueStack, 80, ""},
		{"only service", "services:\n  web:\n    image: x\n", 3000, "web"},
		{"two candidates", "services:\n  a:\n    expose: [80]\n  b:\n    ports: [{target: 80}]\n", 80, ""},
		{"udp", "services:\n  a:\n    expose: [53/udp]\n  b:\n    ports: [{target: 53}]\n", 53, "b"},
		{"variable host port", "services:\n  a:\n    ports: ['${PORT:-80}:9000']\n  b: {}\n", 9000, "a"},
		{"no file", "", 80, ""},
		{"broken file", "services: [", 80, ""},
	} {
		if got := composeServiceOnPort([]byte(c.file), c.port); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

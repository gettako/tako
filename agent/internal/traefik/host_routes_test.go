package traefik

import (
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type routeFile struct {
	HTTP struct {
		Routers map[string]struct {
			Rule        string
			EntryPoints []string `yaml:"entryPoints"`
			Service     string
			Middlewares []string
		}
		Middlewares map[string]any
		Services    map[string]struct {
			LoadBalancer struct {
				HealthCheck map[string]string `yaml:"healthCheck"`
				Servers     []struct{ URL string }
			} `yaml:"loadBalancer"`
		}
	}
}

// answers returns how entryPoint serves host: the first backend URL, "redirect", or "" for no router.
func (f routeFile) answers(t *testing.T, entryPoint, host string) string {
	t.Helper()
	got := ""
	for name, r := range f.HTTP.Routers {
		if len(r.EntryPoints) != 1 || r.EntryPoints[0] != entryPoint || !strings.Contains(r.Rule, "`"+host+"`") || strings.Contains(r.Rule, "!HeaderRegexp") {
			continue
		}
		if got != "" {
			t.Fatalf("%s has two %s routers", host, entryPoint)
		}
		for _, m := range r.Middlewares {
			if _, ok := f.HTTP.Middlewares[m]; !ok {
				t.Fatalf("router %s uses the missing middleware %s", name, m)
			}
			if strings.HasSuffix(m, "-redirect-ssl") {
				got = "redirect"
			}
		}
		svc, ok := f.HTTP.Services[r.Service]
		if !ok || len(svc.LoadBalancer.Servers) == 0 {
			t.Fatalf("router %s has no backend %s", name, r.Service)
		}
		if got == "" {
			got = svc.LoadBalancer.Servers[0].URL
		}
	}
	return got
}

func readRoutes(t *testing.T, path string) routeFile {
	t.Helper()
	var f routeFile
	raw := readFile(t, path)
	if err := yaml.Unmarshal([]byte(raw), &f); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	return f
}

// #272: every domain got the primary port, and HTTPS as soon as one domain had it.
func TestEachDomainKeepsItsOwnPortAndSSL(t *testing.T) {
	dir := t.TempDir()
	hash := "admin:$2b$10$" + strings.Repeat("a", 53)
	cfg := RouteConfig{
		ServiceName: "web", TargetPort: 8080, EnableTLS: true, HealthCheckPath: "/up",
		ContainerNames: []string{"web-r0", "web-r1"},
		Domains:        []string{"app.example.com", "admin.example.com", "plain.example.com", "web.1-2-3-4.sslip.io"},
		Hosts: map[string]HostRoute{
			"admin.example.com": {Port: 9090},
			"plain.example.com": {Port: 9090, Plain: true},
		},
		PathRoutes: []PathRoute{{Domain: "api.example.com", Path: "/v1", Port: 7070, EnableTLS: true}},
		Auth:       DomainAuth{"admin.example.com": {hash}},
	}
	if err := WriteDynamicConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "web.yml")
	check := func(host string) {
		t.Helper()
		f := readRoutes(t, path)
		for _, c := range []struct{ entryPoint, host, want string }{
			{"websecure", "app.example.com", "http://" + host + ":8080"},
			{"web", "app.example.com", "redirect"},
			{"websecure", "admin.example.com", "http://" + host + ":9090"},
			{"web", "admin.example.com", "redirect"},
			{"websecure", "plain.example.com", ""},
			{"web", "plain.example.com", "http://" + host + ":9090"},
			{"web", "web.1-2-3-4.sslip.io", "http://" + host + ":8080"},
			{"websecure", "api.example.com", "http://" + host + ":7070"},
		} {
			if got := f.answers(t, c.entryPoint, c.host); got != c.want {
				t.Errorf("%s on %s = %q, want %q", c.host, c.entryPoint, got, c.want)
			}
		}
		for name, s := range f.HTTP.Services {
			if checked := s.LoadBalancer.HealthCheck != nil; checked != (name == "web") {
				t.Errorf("health check on %s = %v, only the service's own port answers it", name, checked)
			}
		}
	}
	check("web-r0")

	// A dead replica leaves every port, and the ports stay apart.
	if wrote, err := SyncServerHosts(dir, "web", cfg.ContainerNames, func(h string) bool { return h == "web-r1" }); err != nil || !wrote {
		t.Fatalf("wrote=%v err=%v", wrote, err)
	}
	if strings.Contains(readFile(t, path), "web-r0:") {
		t.Fatalf("the dead replica is still routed:\n%s", readFile(t, path))
	}
	check("web-r1")
	if hosts := ServerHosts(dir, "web"); len(hosts) != 1 || hosts[0] != "web-r1" {
		t.Errorf("ServerHosts = %v, want each host once", hosts)
	}
}

func TestComposeDomainWithoutSSLStaysOnHTTP(t *testing.T) {
	dir := t.TempDir()
	routes := []ComposeRoute{{
		TargetService: "app", TargetPort: 3000, EnableTLS: true,
		Domains: []string{"secure.example.com", "plain.example.com"},
		Hosts:   map[string]HostRoute{"plain.example.com": {Plain: true}},
	}}
	if err := WriteComposeRoutes(dir, "stack", "tako-app-stack", routes, false, nil, RateLimit{}, func(string) []string { return []string{"app-1"} }); err != nil {
		t.Fatal(err)
	}
	f := readRoutes(t, filepath.Join(dir, "stack-app-3000.yml"))
	if got := f.answers(t, "web", "plain.example.com"); got != "http://app-1:3000" {
		t.Errorf("plain on web = %q", got)
	}
	if got := f.answers(t, "websecure", "plain.example.com"); got != "" {
		t.Errorf("plain on websecure = %q", got)
	}
	if got := f.answers(t, "websecure", "secure.example.com"); got != "http://app-1:3000" {
		t.Errorf("secure on websecure = %q", got)
	}
}

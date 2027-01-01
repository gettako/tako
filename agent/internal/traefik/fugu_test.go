package traefik

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type fuguRoutes struct {
	HTTP struct {
		Routers map[string]struct {
			Rule        string
			Service     string
			Middlewares []string
		}
		Middlewares map[string]struct {
			Headers struct {
				CustomRequestHeaders map[string]string `yaml:"customRequestHeaders"`
			}
		}
		Services map[string]struct {
			Failover     struct{ Service, Fallback string }
			LoadBalancer struct {
				Servers     []struct{ URL string }
				HealthCheck struct{ Interval string } `yaml:"healthCheck"`
			} `yaml:"loadBalancer"`
		}
	}
}

func readRoute(t *testing.T, dir, name string) (f fuguRoutes, text string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, &f); err != nil {
		t.Fatalf("%v in:\n%s", err, raw)
	}
	return f, string(raw)
}

func protect(t *testing.T, dir string, p Protection) {
	t.Helper()
	if err := SetProtection(dir, p); err != nil {
		t.Fatal(err)
	}
}

func shop() RouteConfig {
	return RouteConfig{
		ServiceName: "shop", ContainerNames: []string{"shop-1", "shop-2"}, TargetPort: 3000, EnableTLS: true,
		Domains:    []string{"shop.test", "admin.shop.test", "shop-1-2-3-4.sslip.io"},
		Hosts:      map[string]HostRoute{"admin.shop.test": {Port: 9000}},
		PathRoutes: []PathRoute{{Domain: "shop.test", Path: "/api", Port: 9000, EnableTLS: true}},
		Auth:       DomainAuth{"admin.shop.test": {"me:$2a$10$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ01234"}},
	}
}

func TestEveryWayInGoesThroughFugu(t *testing.T) {
	dir := t.TempDir()
	protect(t, dir, Protection{"shop": false})
	if err := WriteDynamicConfig(dir, shop()); err != nil {
		t.Fatal(err)
	}
	f, text := readRoute(t, dir, "shop.yml")
	for name, r := range f.HTTP.Routers {
		if slices.Contains(r.Middlewares, "shop-redirect-ssl") {
			continue // answers by itself
		}
		s, ok := f.HTTP.Services[r.Service]
		if !ok || s.Failover.Service != "tako_fugu" {
			t.Errorf("router %s goes to %s, past Fugu:\n%s", name, r.Service, text)
		}
		last := r.Middlewares[len(r.Middlewares)-1]
		headers := f.HTTP.Middlewares[last].Headers.CustomRequestHeaders
		// The way around Fugu opens only after the wait. (#547)
		around := f.HTTP.Services[s.Failover.Fallback].Failover
		if wait := f.HTTP.Services[around.Service].LoadBalancer; len(wait.Servers) != 1 || wait.HealthCheck.Interval != "1m0s" {
			t.Errorf("router %s does not wait for Fugu:\n%s", name, text)
		}
		var want []string
		for _, server := range f.HTTP.Services[around.Fallback].LoadBalancer.Servers {
			want = append(want, server.URL)
		}
		if headers["X-Fugu-Service"] != "shop" || headers["X-Fugu-Backend"] != strings.Join(want, " ") || len(want) != 2 {
			t.Errorf("router %s tells Fugu %v, its fallback has %v", name, headers, want)
		}
	}
	// One of them answers admin.shop.test without credentials.
	if len(f.HTTP.Routers) != 7 {
		t.Errorf("%d routers:\n%s", len(f.HTTP.Routers), text)
	}
}

func TestFailClosedHasNoWayAroundFugu(t *testing.T) {
	dir := t.TempDir()
	protect(t, dir, Protection{"shop": true})
	if err := WriteDynamicConfig(dir, shop()); err != nil {
		t.Fatal(err)
	}
	f, text := readRoute(t, dir, "shop.yml")
	for name, r := range f.HTTP.Routers {
		if r.Service != "tako_fugu" && !slices.Contains(r.Middlewares, "shop-redirect-ssl") {
			t.Errorf("router %s goes to %s", name, r.Service)
		}
	}
	if strings.Contains(text, "failover") {
		t.Errorf("there is a fallback:\n%s", text)
	}
}

func TestAnUnprotectedRouteIsUnchanged(t *testing.T) {
	plain, other := t.TempDir(), t.TempDir()
	protect(t, other, Protection{"blog": true})
	for _, dir := range []string{plain, other} {
		if err := WriteDynamicConfig(dir, shop()); err != nil {
			t.Fatal(err)
		}
	}
	_, a := readRoute(t, plain, "shop.yml")
	_, b := readRoute(t, other, "shop.yml")
	if a != b || strings.Contains(strings.ToLower(a), "fugu") {
		t.Errorf("got:\n%s", b)
	}
}

func TestADeadReplicaLeavesFuguToo(t *testing.T) {
	dir := t.TempDir()
	protect(t, dir, Protection{"shop": false})
	if err := WriteDynamicConfig(dir, shop()); err != nil {
		t.Fatal(err)
	}
	sync := func(alive ...string) string {
		t.Helper()
		if _, err := SyncServerHosts(dir, "shop", []string{"shop-1", "shop-2"}, func(h string) bool { return slices.Contains(alive, h) }); err != nil {
			t.Fatal(err)
		}
		f, _ := readRoute(t, dir, "shop.yml")
		return f.HTTP.Middlewares["shop_fugu"].Headers.CustomRequestHeaders["X-Fugu-Backend"] + ", " +
			f.HTTP.Middlewares["shop-port9000_fugu"].Headers.CustomRequestHeaders["X-Fugu-Backend"]
	}
	if got := sync("shop-2"); got != "http://shop-2:3000, http://shop-2:9000" {
		t.Errorf("one replica: %s", got)
	}
	if got := sync("shop-1", "shop-2"); got != "http://shop-1:3000 http://shop-2:3000, http://shop-1:9000 http://shop-2:9000" {
		t.Errorf("both: %s", got)
	}
}

func TestStaleRoutesFollowTheProtection(t *testing.T) {
	dir := t.TempDir()
	auth := DomainAuth{}
	write := func() {
		t.Helper()
		if err := SyncPreviews(dir, "shop", auth, false, RateLimit{}); err != nil {
			t.Fatal(err)
		}
		if err := WriteDynamicConfig(dir, shop()); err != nil {
			t.Fatal(err)
		}
	}
	preview := shop()
	preview.ConfigName, preview.PathRoutes, preview.Hosts, preview.Auth = "shop-deadbeef", nil, nil, nil
	preview.Domains, preview.EnableTLS = []string{"shop-deadbeef.1.2.3.4.sslip.io"}, false
	if err := WriteDynamicConfig(dir, preview); err != nil {
		t.Fatal(err)
	}
	write()
	if err := WriteFuguConfig(dir, "http://tako-fugu:8480"); err != nil {
		t.Fatal(err)
	}
	check := func(step string, want ...string) {
		t.Helper()
		got, err := StaleRoutes(dir)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("%s: %v %v, want %v", step, got, err, want)
		}
	}
	check("before")
	for _, p := range []Protection{{"shop": false}, {"shop": true}, nil} {
		protect(t, dir, p)
		check("changed", "shop")
		write()
		check("written")
		_, text := readRoute(t, dir, "shop-deadbeef.yml")
		if strings.Contains(text, "X-Fugu-Service") != (p != nil) {
			t.Errorf("preview with %v:\n%s", p, text)
		}
	}
}

// Routes from before the wait have to be written again after an update of the agent. (#547)
func TestARouteWithoutTheWaitIsStale(t *testing.T) {
	dir := t.TempDir()
	protect(t, dir, Protection{"shop": false})
	if err := os.WriteFile(filepath.Join(dir, "shop.yml"), []byte(generatedFor+"shop\n# Fugu: fail open\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := StaleRoutes(dir); err != nil || !slices.Equal(got, []string{"shop"}) {
		t.Errorf("%v %v", got, err)
	}
}

func TestMaintenancePreviewKeepsFuguAndDomainAuth(t *testing.T) {
	dir := t.TempDir()
	protect(t, dir, Protection{"shop": false})
	cfg := shop()
	cfg.MaintenanceMode = true
	if err := WriteDynamicConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	f, text := readRoute(t, dir, "shop.yml")
	for _, name := range []string{"shop-secure", "shop-path0-secure", "shop-port9000-secure-auth0", "shop-port9000-secure-auth0-ask"} {
		router := f.HTTP.Routers[name]
		if len(router.Middlewares) < 2 || router.Middlewares[0] != "shop_maintenance_gate" ||
			!strings.HasSuffix(router.Middlewares[len(router.Middlewares)-1], "_fugu") ||
			f.HTTP.Services[router.Service].Failover.Service != "tako_fugu" {
			t.Errorf("router %s lost its maintenance gate or Fugu: %+v\n%s", name, router, text)
		}
	}
	if got := f.HTTP.Routers["shop-port9000-secure-auth0"].Middlewares; !slices.Contains(got, "shop-auth0") {
		t.Errorf("protected domain lost basic auth: %v", got)
	}
	if got := f.HTTP.Routers["shop-preview"]; got.Service != "shop_maintenance_page" ||
		!slices.Contains(got.Middlewares, "shop_maintenance") {
		t.Errorf("plain router can leave maintenance: %+v", got)
	}
	if stale, _ := StaleRoutes(dir); stale != nil {
		t.Errorf("stale: %v", stale)
	}
}

func TestAnUnreadableProtectionStopsTheRoute(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, protectionFile), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteDynamicConfig(dir, shop()); err == nil {
		t.Error("the route was written without its protection")
	}
}

// A service outside Tako has one address and no container.
func TestARouteToAnotherServer(t *testing.T) {
	for upstream, want := range map[string]struct {
		pass bool
		fugu string
	}{
		"https://panel.example.com:8443": {false, "host=panel.example.com:8443 https://panel.example.com:8443"},
		"http://192.168.1.20:5000":       {true, "http://192.168.1.20:5000"},
	} {
		dir := t.TempDir()
		cfg := RouteConfig{ServiceName: "panel", ContainerName: "tako-app-panel", TargetPort: 80, Upstream: upstream, EnableTLS: true, Domains: []string{"panel.test"}}
		protect(t, dir, Protection{"panel": false})
		if err := WriteDynamicConfig(dir, cfg); err != nil {
			t.Fatal(err)
		}
		route, text := readRoute(t, dir, "panel.yml")
		if got := route.HTTP.Middlewares["panel_fugu"].Headers.CustomRequestHeaders["X-Fugu-Backend"]; got != want.fugu {
			t.Errorf("Fugu gets %q", got)
		}
		if got := route.HTTP.Services["panel"].LoadBalancer.Servers; len(got) != 1 || got[0].URL != upstream {
			t.Errorf("servers: %+v", got)
		}
		if strings.Contains(text, "passHostHeader: false") == want.pass || strings.Contains(text, "tako-app-panel") {
			t.Errorf("%s:\n%s", upstream, text)
		}
		if hosts := ServerHosts(dir, "panel"); len(hosts) != 0 {
			t.Errorf("taken for containers: %v", hosts)
		}
	}
}

// Whatever the address of an external service leads to, a request passes one only once.
func TestARequestPassesOneExternalService(t *testing.T) {
	cfg := RouteConfig{ServiceName: "panel", TargetPort: 80, Upstream: "http://192.168.1.20", EnableTLS: true,
		Domains: []string{"panel.test", "plain.test", "locked.test"}, Hosts: map[string]HostRoute{"plain.test": {Plain: true}},
		PathRoutes: []PathRoute{{Domain: "other.test", Path: "/panel", EnableTLS: true}, {Domain: "other.test", Path: "/open"}},
		Auth:       DomainAuth{"locked.test": {"me:$2a$10$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ01234"}}}
	for _, protected := range []bool{false, true} {
		dir := t.TempDir()
		if protected {
			protect(t, dir, Protection{"panel": false})
		}
		if err := WriteDynamicConfig(dir, cfg); err != nil {
			t.Fatal(err)
		}
		route, text := readRoute(t, dir, "panel.yml")
		if got := route.HTTP.Middlewares["panel_external"].Headers.CustomRequestHeaders["X-Tako-External"]; got != "1" {
			t.Errorf("the mark is %q:\n%s", got, text)
		}
		for name, r := range route.HTTP.Routers {
			if slices.Contains(r.Middlewares, "panel-redirect-ssl") {
				continue // it answers by itself
			}
			if !strings.Contains(r.Rule, "!HeaderRegexp(`X-Tako-External`, `.`)") || !slices.Contains(r.Middlewares, "panel_external") {
				t.Errorf("%s can go round: %s %v", name, r.Rule, r.Middlewares)
			}
		}
	}
	dir := t.TempDir()
	cfg.Upstream = ""
	if err := WriteDynamicConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	if _, text := readRoute(t, dir, "panel.yml"); strings.Contains(text, "X-Tako-External") {
		t.Errorf("a service of Tako is marked:\n%s", text)
	}
}

// A service may take as long to begin its answer as it does without Fugu. The health check alone
// notices a Fugu that hangs. (#690)
func TestFuguDoesNotLimitHowLongAServiceTakes(t *testing.T) {
	dir := t.TempDir()
	if err := WriteFuguConfig(dir, "http://tako-fugu:8480"); err != nil {
		t.Fatal(err)
	}
	if _, text := readRoute(t, dir, FuguFile); strings.Contains(text, "responseHeaderTimeout") || !strings.Contains(text, "timeout: 10s") {
		t.Errorf("got:\n%s", text)
	}
}

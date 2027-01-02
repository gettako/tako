package traefik

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestTheRateLimitCoversEveryRouterThatReachesTheService(t *testing.T) {
	dir := t.TempDir()
	cfg := RouteConfig{
		ServiceName: "app", ContainerName: "c", TargetPort: 80, EnableTLS: true,
		Domains:    []string{"a.example.com", "locked.example.com", "app-1-2-3-4.sslip.io"},
		PathRoutes: []PathRoute{{Domain: "a.example.com", Path: "/api", EnableTLS: true}},
		Auth:       DomainAuth{"locked.example.com": {testUser}},
		RateLimit:  RateLimit{Average: 50, Burst: 100},
	}
	if err := WriteDynamicConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "app.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		HTTP struct {
			Routers map[string]struct {
				Rule        string   `yaml:"rule"`
				Middlewares []string `yaml:"middlewares"`
			} `yaml:"routers"`
			Middlewares map[string]struct {
				RateLimit *struct {
					Average int `yaml:"average"`
					Burst   int `yaml:"burst"`
					Source  struct {
						IPStrategy struct {
							Depth int `yaml:"depth"`
						} `yaml:"ipStrategy"`
					} `yaml:"sourceCriterion"`
				} `yaml:"rateLimit"`
			} `yaml:"middlewares"`
			Services map[string]any `yaml:"services"`
		} `yaml:"http"`
	}
	if err := yaml.Unmarshal(raw, &f); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	limited := 0
	for name, r := range f.HTTP.Routers {
		if slices.Contains(r.Middlewares, "app-redirect-ssl") {
			continue // only sends the visitor to HTTPS
		}
		limited++
		// Traefik only keeps X-Forwarded-For of a proxy it trusts.
		want, rule := []string{"app_limited", "app_limit_page", "app_limit"}, ") && !HeaderRegexp(`X-Forwarded-For`, `.`)"
		if strings.HasSuffix(name, "-proxied") {
			want[2], rule = "app_limit_proxied", ") && HeaderRegexp(`X-Forwarded-For`, `.`)"
		}
		if !strings.HasSuffix(r.Rule, rule) {
			t.Errorf("%s takes the wrong requests: %s", name, r.Rule)
		}
		if len(r.Middlewares) < 3 || !slices.Equal(r.Middlewares[:3], want) {
			t.Errorf("%s does not start with the limit: %v", name, r.Middlewares)
		}
	}
	if limited != 10 {
		t.Errorf("%d routers, want the open, the locked, the one that asks, the preview and the path, each also behind a proxy", limited)
	}
	for name, depth := range map[string]int{"app_limit": 0, "app_limit_proxied": 1} {
		if l := f.HTTP.Middlewares[name].RateLimit; l == nil || l.Average != 50 || l.Burst != 100 || l.Source.IPStrategy.Depth != depth {
			t.Errorf("%s %+v", name, l)
		}
	}
	if f.HTTP.Services["app_page"] == nil {
		t.Error("the page has no service")
	}

	cfg.RateLimit = RateLimit{}
	if err := WriteDynamicConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "app.yml")); strings.Contains(string(raw), "_limit") {
		t.Errorf("a service without a limit has one:\n%s", raw)
	}
}

func TestPreviewsFollowTheRateLimit(t *testing.T) {
	dir := t.TempDir()
	cfg := RouteConfig{ServiceName: "app", ConfigName: "app-deadbeef", ContainerNames: []string{"c1"}, TargetPort: 3000, Domains: []string{"x.sslip.io"}, Priority: PreviewPriority}
	if err := WriteDynamicConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	for _, limit := range []RateLimit{{Average: 5, Burst: 10}, {Average: 7, Burst: 10}, {}} {
		if err := SyncPreviews(dir, "app", nil, false, limit); err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(filepath.Join(dir, "app-deadbeef.yml"))
		var want strings.Builder
		limit.write(&want, "app-deadbeef")
		if !strings.Contains(string(raw), want.String()) || strings.Contains(string(raw), "rateLimit:") != limit.on() ||
			!strings.Contains(string(raw), "http://c1:3000") {
			t.Errorf("%+v:\n%s", limit, raw)
		}
	}
}

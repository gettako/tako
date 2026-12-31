package orchestrator

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func (r *proRig) routes() string {
	raw, err := os.ReadFile(filepath.Join(r.orch.takoPro.routes, StatusPagesFile))
	if err != nil && !os.IsNotExist(err) {
		r.t.Fatal(err)
	}
	return string(raw)
}

func TestStatusPagesFollowTakoPro(t *testing.T) {
	r := newProRig(t)
	ctx := context.Background()
	r.install()
	if r.routes() != "" {
		t.Fatal("a route without a page")
	}

	r.domains = []string{"status.example.com", "status.client.example", "a`) || Host(`b.example"}
	r.orch.tickTakoPro(ctx)
	var config struct {
		HTTP struct {
			Routers map[string]struct {
				Rule    string
				Service string
			}
		}
	}
	if err := yaml.Unmarshal([]byte(r.routes()), &config); err != nil {
		t.Fatal(err)
	}
	if got := config.HTTP.Routers["tako-status-page-1"].Rule; got != "Host(`status.example.com`)" {
		t.Fatalf("rule = %q", got)
	}
	if got := config.HTTP.Routers["tako-status-pages-redirect"].Rule; got != "Host(`status.client.example`) || Host(`status.example.com`)" {
		t.Fatalf("redirect = %q", got)
	}
	if len(config.HTTP.Routers) != 3 {
		t.Fatalf("routers = %+v", config.HTTP.Routers)
	}

	// A service that got the domain keeps it.
	r.exec(`INSERT INTO service_domains (id, service_id, domain, port) VALUES ('d-status', 's', 'status.example.com', 80)`)
	r.orch.tickTakoPro(ctx)
	if got := r.routes(); strings.Contains(got, "status.example.com") || !strings.Contains(got, "status.client.example") {
		t.Fatal(got)
	}

	// The license ends.
	r.domains = nil
	r.orch.tickTakoPro(ctx)
	if r.routes() != "" {
		t.Fatal("the route is still there")
	}

	r.domains = []string{"status.client.example"}
	r.orch.tickTakoPro(ctx)
	if err := r.orch.RemoveTakoPro(ctx, false); err != nil {
		t.Fatal(err)
	}
	if r.routes() != "" {
		t.Fatal("the route is still there after the removal")
	}
}

func TestTakoProHearsTheHealth(t *testing.T) {
	r := newProRig(t)
	r.install()
	if got := r.ticks[len(r.ticks)-1].Services[0].Health; got != "" {
		t.Fatalf("health = %q before anything was seen", got)
	}
	r.orch.health.last = map[string]HealthChange{"s": {State: HealthDown, Detail: "Node a is offline"}}
	r.orch.tickTakoPro(context.Background())
	for _, s := range r.ticks[len(r.ticks)-1].Services {
		if s.ID == "s" && s.Health == HealthDown {
			return
		}
	}
	t.Fatal("it does not know that the service is down")
}

func TestTakoProHearsTheAddress(t *testing.T) {
	r := newProRig(t)
	r.install()
	address := func() string {
		r.orch.tickTakoPro(context.Background())
		for _, s := range r.ticks[len(r.ticks)-1].Services {
			if s.ID == "s" {
				return s.Address
			}
		}
		t.Fatal("there is no service")
		return ""
	}
	r.exec(`DELETE FROM service_domains`)
	if got := address(); got != "" {
		t.Fatalf("address = %q without a domain", got)
	}
	r.exec(`INSERT INTO service_domains (id, service_id, domain, port, ssl, path) VALUES ('d1', 's', 'a.sslip.io', 80, 1, '/')`)
	if got := address(); got != "http://a.sslip.io/" {
		t.Fatalf("address = %q", got)
	}
	r.exec(`INSERT INTO service_domains (id, service_id, domain, port, ssl, is_primary, path) VALUES ('d2', 's', 'shop.example.com', 80, 1, 1, '/shop')`)
	if got := address(); got != "https://shop.example.com/shop" {
		t.Fatalf("address = %q", got)
	}
}

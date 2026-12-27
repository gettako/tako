package traefik

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWritePlaceholderConfigRoutesEachDomainBelowTheApp(t *testing.T) {
	dir := t.TempDir()
	if err := WritePlaceholderConfig(dir, []string{"shop.example.com", "b.example.com", "app-1-2-3-4.sslip.io"}, nil, "http://tako-agent:8088"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, PlaceholderFile))
	if err != nil {
		t.Fatal(err)
	}
	cfg := string(raw)

	for _, want := range []string{
		"Host(`shop.example.com`)", "Host(`b.example.com`)", "Host(`app-1-2-3-4.sslip.io`)",
		"url: \"http://tako-agent:8088\"",
	} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config lacks %s:\n%s", want, cfg)
		}
	}
	// The app's routers run at 100 (preview 50); the console's catch-all at 1.
	if strings.Contains(cfg, "priority: 100") || !strings.Contains(cfg, "priority: 2") {
		t.Errorf("placeholder routers must sit at priority 2:\n%s", cfg)
	}
	// One certificate order per domain: a domain that does not resolve to the node must not
	// hold back the others.
	if strings.Count(cfg, "certResolver: letsencrypt") != 2 {
		t.Errorf("want one TLS router per custom domain (2):\n%s", cfg)
	}
	if strings.Contains(cfg, "Host(`shop.example.com`) || Host(`b.example.com`)") {
		t.Errorf("domains must not share a router:\n%s", cfg)
	}
	// The challenge path is never answered by the placeholder.
	if !strings.Contains(cfg, "!PathPrefix(`/.well-known/acme-challenge/`)") {
		t.Errorf("the ACME challenge path must stay open:\n%s", cfg)
	}
	// An sslip.io domain has no certificate: HTTP only.
	sslip := cfg[strings.Index(cfg, "app-1-2-3-4"):]
	if strings.Contains(strings.SplitN(sslip, "service:", 2)[0], "websecure") {
		t.Errorf("an sslip.io domain must not get a TLS router:\n%s", cfg)
	}
}

func TestWritePlaceholderConfigSkipsUnsafeDomainsAndDuplicates(t *testing.T) {
	dir := t.TempDir()
	err := WritePlaceholderConfig(dir, []string{"ok.example.com", "OK.example.com", "bad`) || Host(`x", "", "a b.com", "*"}, nil, "http://tako-agent:8088")
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := os.ReadFile(filepath.Join(dir, PlaceholderFile))
	if strings.Count(string(cfg), "Host(`ok.example.com`)") != 2 { // secure + web router
		t.Errorf("duplicate domain written twice:\n%s", cfg)
	}
	for _, bad := range []string{"bad`", "a b.com", "Host(`*`)", "Host(``)"} {
		if strings.Contains(string(cfg), bad) {
			t.Errorf("unsafe domain %q reached the config:\n%s", bad, cfg)
		}
	}
}

func TestWritePlaceholderConfigDropsDomainsThatLeft(t *testing.T) {
	dir := t.TempDir()
	if err := WritePlaceholderConfig(dir, []string{"a.example.com"}, nil, "http://tako-agent:8088"); err != nil {
		t.Fatal(err)
	}
	if err := WritePlaceholderConfig(dir, nil, nil, "http://tako-agent:8088"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, PlaceholderFile))
	if err != nil || strings.Contains(string(raw), "a.example.com") {
		t.Fatalf("a stale route is left behind: %v\n%s", err, raw)
	}
	// Domains that nobody attached still get a page, below every other route.
	if strings.Count(string(raw), "priority: -1") != 2 || !strings.Contains(string(raw), "X-Tako-Placeholder: unknown_domain") {
		t.Errorf("no page for unknown domains:\n%s", raw)
	}
}

func TestPlaceholderFileIsNotTouchedByRemovingAService(t *testing.T) {
	dir := t.TempDir()
	if err := WritePlaceholderConfig(dir, []string{"a.example.com"}, nil, "http://tako-agent:8088"); err != nil {
		t.Fatal(err)
	}
	// A service called "tako" owns tako.yml and tako-*.yml.
	if err := RemoveDynamicConfig(dir, "tako"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, PlaceholderFile)); err != nil {
		t.Fatalf("removing a service deleted the placeholder file: %v", err)
	}
}

// topLevelKeys lists the mapping keys at one indentation level under a section, in order.
func routerKeys(cfg string) []string {
	var keys []string
	in := false
	for _, line := range strings.Split(cfg, "\n") {
		switch {
		case line == "  routers:":
			in = true
		case strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   ") && line != "  routers:":
			in = false
		case in && strings.HasPrefix(line, "    ") && !strings.HasPrefix(line, "     ") && strings.HasSuffix(line, ":"):
			keys = append(keys, strings.TrimSpace(strings.TrimSuffix(line, ":")))
		}
	}
	return keys
}

// A dotted sslip.io domain and its dashed canonical form sanitize to the same string; the file
// must still never repeat a router name, or Traefik rejects the whole file.
func TestPlaceholderRouterNamesAreUniqueForDottedAndDashedDomains(t *testing.T) {
	dir := t.TempDir()
	domains := []string{
		"app.203.0.113.7.sslip.io", "app-203-0-113-7.sslip.io",
		"shop.example.com", "shop-example.com", "shop.example-com", "shop-example-com",
	}
	if err := WritePlaceholderConfig(dir, domains, nil, "http://tako-agent:8088"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, PlaceholderFile))
	seen := map[string]bool{}
	keys := routerKeys(string(raw))
	for _, k := range keys {
		if seen[k] {
			t.Fatalf("router %q is defined twice:\n%s", k, raw)
		}
		seen[k] = true
	}
	// 2 sslip domains (HTTP only) + 4 custom domains and the unknown ones (TLS and HTTP routers).
	if want := 2 + 5*2; len(keys) != want {
		t.Fatalf("routers = %d, want %d:\n%s", len(keys), want, raw)
	}
	for _, d := range domains {
		if !strings.Contains(string(raw), "Host(`"+d+"`)") {
			t.Errorf("%s lost its route", d)
		}
	}
}

func TestPlaceholderStateIsSetPerDomain(t *testing.T) {
	dir := t.TempDir()
	if err := WritePlaceholderConfig(dir, []string{"on.example.com", "off.example.com"}, map[string]string{"off.example.com": "stopped"}, "http://tako-agent:8088"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, PlaceholderFile))
	cfg := string(raw)
	for _, want := range []string{"X-Tako-Placeholder: undeployed", "X-Tako-Placeholder: stopped"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("missing %q:\n%s", want, cfg)
		}
	}
	// off.example.com's routers use the stopped middleware, on.example.com's the undeployed one.
	for _, c := range []struct{ host, mw string }{{"off.example.com", "tako-placeholder-stopped"}, {"on.example.com", "tako-placeholder-undeployed"}} {
		i := strings.Index(cfg, "Host(`"+c.host+"`)")
		block := cfg[i:]
		if j := strings.Index(block[1:], "Host(`"); j > 0 {
			block = block[:j+1]
		}
		if !strings.Contains(block, "- "+c.mw) {
			t.Errorf("%s does not use %s:\n%s", c.host, c.mw, block)
		}
	}
}

// Regression test for #278: *.domains and localhost were sent to HTTPS with a certificate that can
// never be issued, and a *.domain had no placeholder at all.
func TestDomainsWithoutACertificateStayOnHTTP(t *testing.T) {
	dir := t.TempDir()
	hosts := []string{"*.example.com", "localhost", "app.localhost"}
	if err := WritePlaceholderConfig(dir, hosts, nil, "http://tako-agent:8088"); err != nil {
		t.Fatal(err)
	}
	if err := WriteDynamicConfig(dir, RouteConfig{
		ServiceName: "web", ConfigName: "web", Domains: hosts, TargetPort: 3000, EnableTLS: true,
		PathRoutes: []PathRoute{{Domain: "localhost", Path: "/api", EnableTLS: true}},
	}); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{PlaceholderFile, "web.yml"} {
		raw, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		cfg, _, _ := strings.Cut(string(raw), "    tako-placeholder-unknown-secure:")
		for _, host := range hosts {
			if !strings.Contains(cfg, "Host(`"+host+"`)") {
				t.Errorf("%s has no route for %s:\n%s", file, host, cfg)
			}
		}
		for _, bad := range []string{"websecure", "certResolver", "redirect-ssl"} {
			if strings.Contains(cfg, bad) {
				t.Errorf("%s contains %s:\n%s", file, bad, cfg)
			}
		}
	}
}

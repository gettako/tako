package traefik

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWritePlaceholderConfigRoutesEachDomainBelowTheApp(t *testing.T) {
	dir := t.TempDir()
	if err := WritePlaceholderConfig(dir, []string{"shop.example.com", "b.example.com", "app-1-2-3-4.sslip.io"}, "http://tako-agent:8088"); err != nil {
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
	err := WritePlaceholderConfig(dir, []string{"ok.example.com", "OK.example.com", "bad`) || Host(`x", "", "a b.com", "*.example.com"}, "http://tako-agent:8088")
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := os.ReadFile(filepath.Join(dir, PlaceholderFile))
	if strings.Count(string(cfg), "Host(`ok.example.com`)") != 2 { // secure + web router
		t.Errorf("duplicate domain written twice:\n%s", cfg)
	}
	for _, bad := range []string{"bad`", "a b.com", "*.example.com", "Host(``)"} {
		if strings.Contains(string(cfg), bad) {
			t.Errorf("unsafe domain %q reached the config:\n%s", bad, cfg)
		}
	}
}

func TestWritePlaceholderConfigRemovesTheFileWhenNothingIsLeft(t *testing.T) {
	dir := t.TempDir()
	if err := WritePlaceholderConfig(dir, []string{"a.example.com"}, "http://tako-agent:8088"); err != nil {
		t.Fatal(err)
	}
	if err := WritePlaceholderConfig(dir, nil, "http://tako-agent:8088"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, PlaceholderFile)); !os.IsNotExist(err) {
		t.Fatalf("a stale placeholder file is left behind: %v", err)
	}
}

func TestPlaceholderFileIsNotTouchedByRemovingAService(t *testing.T) {
	dir := t.TempDir()
	if err := WritePlaceholderConfig(dir, []string{"a.example.com"}, "http://tako-agent:8088"); err != nil {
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

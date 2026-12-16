package api

import (
	"net/http/httptest"
	"testing"
)

func TestExtractRequestIP_TrustedProxies(t *testing.T) {
	cases := []struct {
		name   string
		remote string
		xff    string
		xrip   string
		want   string
	}{
		{"direct public client ignores spoofed XFF", "198.51.100.9:4000", "1.2.3.4", "", "198.51.100.9"},
		{"direct public client ignores spoofed X-Real-IP", "198.51.100.9:4000", "", "1.2.3.4", "198.51.100.9"},
		{"loopback proxy trusted", "127.0.0.1:1", "203.0.113.7", "", "203.0.113.7"},
		{"rfc1918 10/8 proxy trusted (Incus/docker)", "10.201.52.10:1", "203.0.113.7", "", "203.0.113.7"},
		{"rfc1918 172.16/12 trusted", "172.18.0.5:1", "203.0.113.7", "", "203.0.113.7"},
		{"rfc1918 192.168/16 trusted", "192.168.1.2:1", "203.0.113.7", "", "203.0.113.7"},
		{"ipv6 ula trusted", "[fd00::1]:1", "203.0.113.7", "", "203.0.113.7"},
		{"ipv6 loopback trusted", "[::1]:1", "203.0.113.7", "", "203.0.113.7"},
		{"rightmost untrusted wins over client-supplied leftmost", "10.0.0.2:1", "6.6.6.6, 203.0.113.7", "", "203.0.113.7"},
		{"trusted hops on the right are skipped", "10.0.0.2:1", "203.0.113.50, 10.0.0.1", "", "203.0.113.50"},
		{"all hops trusted falls back to leftmost", "10.0.0.2:1", "10.0.0.9, 10.0.0.1", "", "10.0.0.9"},
		{"x-real-ip used when no XFF", "10.0.0.2:1", "", "203.0.113.8", "203.0.113.8"},
		{"garbage XFF entry skipped", "10.0.0.2:1", "203.0.113.7, not-an-ip", "", "203.0.113.7"},
		{"no headers uses remote", "10.0.0.2:1", "", "", "10.0.0.2"},
		{"remote without port", "198.51.100.9", "1.2.3.4", "", "198.51.100.9"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = c.remote
			if c.xff != "" {
				r.Header.Set("X-Forwarded-For", c.xff)
			}
			if c.xrip != "" {
				r.Header.Set("X-Real-IP", c.xrip)
			}
			if got := extractRequestIP(r); got != c.want {
				t.Fatalf("got %q want %q", got, c.want)
			}
		})
	}
}

func TestConfigureTrustedProxies(t *testing.T) {
	t.Cleanup(func() { _ = ConfigureTrustedProxies("") })

	if err := ConfigureTrustedProxies("203.0.113.0/24, 198.51.100.77"); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Forwarded-For", "9.9.9.9")

	r.RemoteAddr = "203.0.113.5:1"
	if got := extractRequestIP(r); got != "9.9.9.9" {
		t.Fatalf("configured CIDR proxy should be trusted, got %s", got)
	}
	r.RemoteAddr = "198.51.100.77:1"
	if got := extractRequestIP(r); got != "9.9.9.9" {
		t.Fatalf("configured single IP proxy should be trusted, got %s", got)
	}
	// override replaces the defaults: private ranges are no longer trusted
	r.RemoteAddr = "10.0.0.2:1"
	if got := extractRequestIP(r); got != "10.0.0.2" {
		t.Fatalf("defaults must be replaced by override, got %s", got)
	}

	if err := ConfigureTrustedProxies("not-a-cidr"); err == nil {
		t.Fatal("invalid entry must be rejected")
	}
	// a rejected config leaves the previous one in place
	r.RemoteAddr = "203.0.113.5:1"
	if got := extractRequestIP(r); got != "9.9.9.9" {
		t.Fatalf("failed config must not change state, got %s", got)
	}

	if err := ConfigureTrustedProxies(""); err != nil {
		t.Fatal(err)
	}
	r.RemoteAddr = "10.0.0.2:1"
	if got := extractRequestIP(r); got != "9.9.9.9" {
		t.Fatalf("empty restores defaults, got %s", got)
	}
}

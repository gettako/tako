package upstream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestAddressesOfTheNodeAreRefused(t *testing.T) {
	networks := []netip.Prefix{netip.MustParsePrefix("198.51.100.4/32"), netip.MustParsePrefix("172.18.0.0/16")}
	for address, want := range map[string]string{
		"127.0.0.1": "node itself", "::1": "node itself", "0.0.0.0": "node itself", "198.51.100.4": "node itself",
		"169.254.169.254": "metadata", "fe80::1": "metadata", "100.100.100.200": "metadata", "fd00:ec2::254": "metadata",
		"168.63.129.16": "metadata", "192.0.0.192": "metadata",
		"64:ff9b::198.51.100.4": "node itself", "64:ff9b::169.254.169.254": "metadata", "64:ff9b::198.51.100.5": "",
		"172.18.0.9": "Docker", "224.0.0.1": "single server",
		"192.168.1.20": "", "10.0.0.5": "", "198.51.100.5": "", "2001:db8::1": "",
	} {
		if got := refused(netip.MustParseAddr(address), networks); (got == "") != (want == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", address, got, want)
		}
	}
	// This machine too, through the real lookup and in every way to write it.
	for _, address := range []string{"http://localhost:1", "http://127.0.0.1:1", "http://[::1]:1", "http://[::ffff:127.0.0.1]:1", "http://169.254.169.254", "http://"} {
		if got := Check(context.Background(), address, nil); got.Refused == "" {
			t.Errorf("%s: %+v", address, got)
		}
	}
}

func TestWhatAnUpstreamAnswers(t *testing.T) {
	status := 200
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			t.Errorf("followed a redirect to %s", r.URL)
		}
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(status)
	})
	srv := httptest.NewServer(handler)
	defer srv.Close()
	secure := httptest.NewTLSServer(handler)
	defer secure.Close()
	// The test server is on this machine, which check refuses otherwise.
	refusedBefore := loopback
	loopback = func(netip.Addr) bool { return false }
	defer func() { loopback = refusedBefore }()
	for code, want := range map[int]string{200: "", 302: "", 404: "", 401: "", 500: "answers with 500", 503: "answers with 503"} {
		status = code
		if got := Check(context.Background(), srv.URL, nil); got.Refused != "" || (got.Down == "") != (want == "") || !strings.Contains(got.Down, want) {
			t.Errorf("%d: %+v", code, got)
		}
	}
	if got := Check(context.Background(), secure.URL, nil); !strings.Contains(got.Down, "certificate is not valid") {
		t.Errorf("an unknown certificate: %+v", got)
	}
	srv.Close()
	if got := Check(context.Background(), srv.URL, nil); !strings.Contains(got.Down, "cannot be reached") {
		t.Errorf("nobody there: %+v", got)
	}
}

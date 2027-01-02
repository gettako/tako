package fugu

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// The samples go to Traefik whatever the host is, so they never leave the node.
func TestSamplesOnlyGoToTraefik(t *testing.T) {
	var got []string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := ""
		if r.TLS != nil {
			name = r.TLS.ServerName
		}
		got = append(got, r.Method+" "+r.Host+" "+name+" "+r.RequestURI)
		switch r.URL.Path {
		case "/m/.env":
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"status":403,"state":"banned","ip":"192.0.2.7"}`)
		case "/m/sql":
			http.Redirect(w, r, "https://elsewhere.example.com/", http.StatusFound)
		default:
			fmt.Fprint(w, "<html>"+strings.Repeat("x", 10_000))
		}
	})
	in := Samples{Host: "shop.example.com", Mark: "/m/", Paths: []string{"/m/.env", "/m/sql?id=1%27%20OR%20%271%27=%271", "/m/xss"}}
	want := []SampleAnswer{{Status: 403, State: "banned"}, {Status: 302}, {Status: 200}}

	for _, secure := range []bool{false, true} {
		got = nil
		name := ""
		server := httptest.NewUnstartedServer(handler)
		if in.TLS = secure; secure {
			server.StartTLS()
			name = "shop.example.com"
		} else {
			server.Start()
		}
		out := sendSamples(t.Context(), server.Listener.Addr().String(), in)
		server.Close()
		if !slices.Equal(out.Answers, want) || out.From != "127.0.0.1" {
			t.Errorf("TLS %v: %+v", secure, out)
		}
		for i, line := range got {
			if line != "GET shop.example.com "+name+" "+in.Paths[i] {
				t.Errorf("TLS %v: asked for %q", secure, line)
			}
		}
		if len(got) != 3 {
			t.Errorf("TLS %v: %d requests", secure, len(got))
		}
		if out := sendSamples(t.Context(), server.Listener.Addr().String(), in); out.Answers[0].Error == "" {
			t.Errorf("TLS %v: a Traefik that is gone answered %+v", secure, out.Answers[0])
		}
	}
}

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/storetest"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestCheckDomainDNS(t *testing.T) {
	orig := lookupDomainIPs
	t.Cleanup(func() { lookupDomainIPs = orig })

	cases := []struct {
		name   string
		ips    []net.IP
		err    error
		status string
	}{
		{"here", []net.IP{net.ParseIP("203.0.113.5")}, nil, "resolves_here"},
		{"here among several", []net.IP{net.ParseIP("198.51.100.1"), net.ParseIP("203.0.113.5")}, nil, "resolves_here"},
		{"elsewhere", []net.IP{net.ParseIP("198.51.100.1")}, nil, "resolves_elsewhere"},
		{"no record", nil, errors.New("no such host"), "unresolved"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lookupDomainIPs = func(context.Context, string) ([]net.IP, error) { return c.ips, c.err }
			got := checkDomainDNS(context.Background(), "app.example.com", "203.0.113.5")
			if got.Status != c.status {
				t.Fatalf("status = %q, want %q", got.Status, c.status)
			}
			if got.Record != "A app.example.com 203.0.113.5" {
				t.Fatalf("record = %q", got.Record)
			}
		})
	}
}

func TestServiceDomainDNSCheckEndpoint(t *testing.T) {
	orig := lookupDomainIPs
	t.Cleanup(func() { lookupDomainIPs = orig })
	lookupDomainIPs = func(context.Context, string) ([]net.IP, error) { return nil, errors.New("no such host") }

	dbConn, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer dbConn.Close()
	if err := storetest.Migrate(dbConn); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(dbConn, events.NewBus(), "test-secret")
	router := newTestRouter(t, dbConn, orch)
	ctx := context.Background()
	_, _ = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "node-dns", Name: "node-dns", IpAddress: "203.0.113.9"})
	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "p", NodeID: "node-dns", Name: "d", Slug: "dns-app", Type: "app", Image: "nginx:alpine"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/domains/dns-check", strings.NewReader(`{"domain":"app.example.com"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var got DomainDNS
	_ = json.NewDecoder(rec.Body).Decode(&got)
	if rec.Code != http.StatusOK || got.Status != "unresolved" || got.Record != "A app.example.com 203.0.113.9" {
		t.Fatalf("unexpected result %d %+v", rec.Code, got)
	}
}

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestNodeIngressStatus_ReportedStoredAndWarnedOnDomainAssign(t *testing.T) {
	dbConn, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer dbConn.Close()
	if err := store.Migrate(dbConn); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(dbConn, events.NewBus(), "test-secret")
	router := newTestRouter(t, dbConn, orch)
	ctx := context.Background()

	nodeStatus := func(id string) string {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/"+id, nil))
		var n NodeResponse
		_ = json.NewDecoder(rec.Body).Decode(&n)
		return n.IngressStatus
	}

	// An agent without ingress reports it on register.
	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "node-noing", Name: "node-noing", IpAddress: "10.0.0.70", IngressStatus: "disabled"}); err != nil {
		t.Fatal(err)
	}
	if got := nodeStatus("node-noing"); got != "disabled" {
		t.Fatalf("want disabled, got %q", got)
	}

	// Nodes that never report (older agents) stay active, and an empty report changes nothing.
	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "node-old", Name: "node-old", IpAddress: "10.0.0.71"}); err != nil {
		t.Fatal(err)
	}
	if got := nodeStatus("node-old"); got != "active" {
		t.Fatalf("existing node default must be active, got %q", got)
	}
	if _, err := orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "node-noing"}); err != nil {
		t.Fatal(err)
	}
	if got := nodeStatus("node-noing"); got != "disabled" {
		t.Fatalf("heartbeat without status must keep disabled, got %q", got)
	}

	// Assigning a domain to a node without ingress succeeds with a warning.
	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "p", NodeID: "node-noing", Name: "A", Slug: "a", Type: "app", Image: "nginx", Ports: []int32{80}})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"domain": "a.example.com", "port": 80})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/domains", bytes.NewReader(body)))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"warning":"Node node-noing has no active ingress (disabled)`) {
		t.Fatalf("want 201 with warning, got %d %s", rec.Code, rec.Body.String())
	}

	// Enabling Traefik later: the next heartbeat flips it to active with the same identity.
	if _, err := orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "node-noing", IngressStatus: "active"}); err != nil {
		t.Fatal(err)
	}
	if got := nodeStatus("node-noing"); got != "active" {
		t.Fatalf("want active after enabling, got %q", got)
	}
	srv2, _ := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "p", NodeID: "node-noing", Name: "B", Slug: "b", Type: "app", Image: "nginx", Ports: []int32{80}})
	body, _ = json.Marshal(map[string]any{"domain": "b.example.com", "port": 80})
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv2.ID+"/domains", bytes.NewReader(body)))
	if strings.Contains(rec.Body.String(), `"warning"`) {
		t.Fatalf("no warning expected on an active node: %s", rec.Body.String())
	}
}

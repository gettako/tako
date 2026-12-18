package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestNodeReportsAgentBuild(t *testing.T) {
	router, orch, database := setupSystemTestRouter(t)
	defer database.Close()
	ctx := context.Background()

	for _, id := range []string{"node-new", "node-old"} {
		if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: id, Name: id, IpAddress: "10.0.0.30", Role: "worker"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "node-new", AgentCommit: "43ddb30aa11bb22cc33dd44ee55ff66778899aab", AgentChannel: "nightly", AgentBuildTime: "2026-12-18T10:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	// An agent that predates the report sends nothing.
	if _, err := orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "node-old"}); err != nil {
		t.Fatal(err)
	}

	get := func(id string) map[string]any {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/nodes/"+id, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", id, w.Code, w.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}

	n := get("node-new")
	if n["agentVersion"] != "nightly+43ddb30" || n["agentCommit"] != "43ddb30aa11bb22cc33dd44ee55ff66778899aab" || n["agentChannel"] != "nightly" {
		t.Fatalf("reported build not returned: %v", n)
	}
	// This test binary has no build info, so the two cannot be ordered.
	if n["agentBuild"] != "differs" {
		t.Fatalf("agentBuild = %v", n["agentBuild"])
	}

	o := get("node-old")
	if o["agentVersion"] != "" || o["agentBuild"] != "unknown" {
		t.Fatalf("an unreporting agent must not get an invented version: %v", o)
	}
}

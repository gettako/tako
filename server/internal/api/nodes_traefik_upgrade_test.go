package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestTraefikUpgradeRefusedWhileAgentOffline(t *testing.T) {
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
	_, _ = testutil.RegisterNode(orch, context.Background(), &takov1.RegisterNodeRequest{NodeId: "node-up", Name: "node-up", IpAddress: "10.0.0.70"})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/nodes/node-up/traefik/upgrade", nil))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "not connected") {
		t.Fatalf("offline agent: %d %s", rec.Code, rec.Body.String())
	}
	logs, _ := orch.Queries().ListAuditLogs(context.Background(), db.ListAuditLogsParams{Limit: 50})
	for _, l := range logs {
		if l.Action == "upgrade_node_traefik" {
			t.Error("an upgrade that never started was audited as one")
		}
	}
}

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestTraefikUpgradeRefusedWhileAgentOffline(t *testing.T) {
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

func TestTraefikVersionFromTheAgent(t *testing.T) {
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
	_, _ = testutil.RegisterNode(orch, context.Background(), &takov1.RegisterNodeRequest{NodeId: "node-ver", Name: "node-ver", IpAddress: "10.0.0.71"})

	get := func() map[string]string {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/node-ver/traefik/version", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		var out map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	if got := get(); got["current"] != "" {
		t.Fatalf("offline agent must report nothing, got %v", got)
	}

	tasks := make(chan *takov1.MasterTask, 2)
	sess := orch.RegisterAgentSession("node-ver", tasks)
	defer orch.UnregisterAgentSession("node-ver")
	defer close(tasks)
	go func() {
		for task := range tasks {
			msg := "unexpected"
			if task.GetContainerAction().GetAction() == "traefik-version" {
				msg = `{"current":"v3.1.0","pinned":"v3.8.3"}`
			}
			sess.HandleResult(&takov1.AgentTaskResult{
				TaskId: task.GetTaskId(),
				Result: &takov1.AgentTaskResult_ContainerActionResult{ContainerActionResult: &takov1.ContainerActionResponse{Success: true, Message: msg}},
			})
		}
	}()
	if got := get(); got["current"] != "v3.1.0" || got["pinned"] != "v3.8.3" {
		t.Fatalf("got %v", got)
	}
}

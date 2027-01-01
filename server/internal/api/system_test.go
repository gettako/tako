package api_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"gettako.dev/tako/internal/testutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/api"
	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/storetest"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func setupSystemTestRouter(t *testing.T) (http.Handler, *orchestrator.Orchestrator, *sql.DB) {
	database, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}

	if err := storetest.Migrate(database); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	if err := store.SeedDefaultAdmin(context.Background(), database, "admin@gettako.dev", "secret12345"); err != nil {
		t.Fatalf("SeedDefaultAdmin failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(database, bus, "test-master-token")
	user, err := orch.Queries().GetUserByEmail(context.Background(), "admin@gettako.dev")
	if err != nil {
		t.Fatalf("GetAdminUser failed: %v", err)
	}
	token := "test-admin-token-" + user.ID
	orch.RegisterUserSession(token, user)

	router := api.CheckAnswers(t, api.NewRouter(database, orch))

	testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" && r.Header.Get("Cookie") == "" && r.Header.Get("X-No-Auth") != "true" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		router.ServeHTTP(w, r)
	})

	return testHandler, orch, database
}

func TestSystemVersionEndpoint(t *testing.T) {
	router, _, database := setupSystemTestRouter(t)
	defer database.Close()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/system/version", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}

	var resp api.SystemVersionResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode version response: %v", err)
	}

	if resp.CurrentVersion == "" {
		t.Errorf("expected non-empty current version")
	}
	if resp.CheckedAt == "" {
		t.Errorf("expected non-empty checkedAt")
	}
}

func TestSystemVersionCheckEndpoint(t *testing.T) {
	router, _, database := setupSystemTestRouter(t)
	defer database.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/system/version/check", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}

	var resp api.SystemVersionResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode version check response: %v", err)
	}

	if resp.CurrentVersion == "" {
		t.Errorf("expected non-empty current version")
	}
	if resp.CheckedAt == "" {
		t.Errorf("expected non-empty checkedAt")
	}
}

func TestSystemUpdateIsTraefikOnly(t *testing.T) {
	router, orch, database := setupSystemTestRouter(t)
	defer database.Close()

	if _, err := testutil.RegisterNode(orch, context.Background(), &takov1.RegisterNodeRequest{NodeId: "node-worker-upd", Name: "Worker Update Test", IpAddress: "10.0.0.9"}); err != nil {
		t.Fatalf("RegisterNode failed: %v", err)
	}
	post := func(target string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(api.SystemUpdateRequest{Target: target})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/system/update", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	// #327: an update no node accepted is not a success.
	if w := post("traefik"); w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), `"error":"No node accepted the Traefik update: Worker Update Test`) {
		t.Fatalf("no agent connected: %d %s", w.Code, w.Body)
	}
	connect := func(id string, accept bool) {
		tasks := make(chan *takov1.MasterTask, 1)
		sess := orch.RegisterAgentSession(id, tasks)
		go func() {
			for task := range tasks {
				ok := accept && task.GetContainerAction().GetAction() == "update-traefik"
				sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.TaskId, Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Success: ok, Message: "no space left"},
				}})
			}
		}()
		t.Cleanup(func() { close(tasks) })
	}
	update := func() (resp api.SystemUpdateResponse) {
		t.Helper()
		w := post("traefik")
		if err := json.NewDecoder(w.Body).Decode(&resp); err != nil || w.Code != http.StatusOK || len(resp.UpdatedComponents) != 1 {
			t.Fatalf("update = %d %+v (%v)", w.Code, resp, err)
		}
		return resp
	}
	connect("node-worker-upd", true)
	if resp := update(); !resp.Success || len(resp.Nodes) != 1 || !resp.Nodes[0].OK {
		t.Fatalf("every node accepted: %+v", resp)
	}
	if _, err := testutil.RegisterNode(orch, context.Background(), &takov1.RegisterNodeRequest{NodeId: "node-full", Name: "Full", IpAddress: "10.0.0.10"}); err != nil {
		t.Fatal(err)
	}
	connect("node-full", false)
	resp := update()
	if resp.Success || !strings.Contains(resp.Message, "1 of 2 nodes") || !strings.Contains(resp.Message, "Full (no space left)") {
		t.Fatalf("one node refused: %+v", resp)
	}
	for _, n := range resp.Nodes {
		if n.OK != (n.NodeID == "node-worker-upd") || n.OK != (n.Error == "") {
			t.Errorf("node = %+v", n)
		}
	}

	// The old targets are gone; Tako updates through /system/ota.
	for _, target := range []string{"all", "agents", "control-plane", ""} {
		if w := post(target); w.Code != http.StatusBadRequest {
			t.Errorf("target %q: expected 400, got %d", target, w.Code)
		}
	}
	// The per-node agent update endpoint is gone too.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/nodes/node-worker-upd/update", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK || rec.Code == http.StatusAccepted {
		t.Fatalf("the old node update endpoint must not answer, got %d", rec.Code)
	}
}

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

type actionLog struct {
	mu      sync.Mutex
	actions []string
}

func (l *actionLog) add(a string) { l.mu.Lock(); l.actions = append(l.actions, a); l.mu.Unlock() }
func (l *actionLog) snapshot() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.actions...)
}

// waitFor polls the log until pred holds for it.
func (l *actionLog) waitFor(t *testing.T, what string, pred func([]string) bool) []string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if s := l.snapshot(); pred(s) {
			return s
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; got %v", what, l.snapshot())
	return nil
}

func lastWithPrefix(actions []string, prefix string) string {
	for i := len(actions) - 1; i >= 0; i-- {
		if strings.HasPrefix(actions[i], prefix) {
			return actions[i]
		}
	}
	return ""
}

func TestPlaceholderFollowsTheServiceLifecycle(t *testing.T) {
	dbConn, err := store.OpenDB(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer dbConn.Close()
	if err := storetest.Migrate(dbConn); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(dbConn, events.NewBus(), "test-secret")
	orch.EnablePlaceholderSync()
	router := newTestRouter(t, dbConn, orch)
	ctx := context.Background()

	_, _ = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "node-ph", Name: "node-ph", IpAddress: "10.0.0.60"})
	taskChan := make(chan *takov1.MasterTask, 32)
	sess := orch.RegisterAgentSession("node-ph", taskChan)
	defer orch.UnregisterAgentSession("node-ph")
	log := &actionLog{}
	go func() {
		for task := range taskChan {
			if ca := task.GetContainerAction(); ca != nil {
				log.add(ca.GetAction())
				sess.HandleResult(&takov1.AgentTaskResult{
					TaskId: task.GetTaskId(),
					Result: &takov1.AgentTaskResult_ContainerActionResult{ContainerActionResult: &takov1.ContainerActionResponse{Success: true, Message: "ok"}},
				})
			}
		}
	}()
	defer close(taskChan)

	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "proj-ph", NodeID: "node-ph", Name: "Shop", Slug: "shop", Type: "app",
		Image: "nginx:alpine", Ports: []int32{8080}, Domains: []string{"shop.example.com"},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Live: a deployment went live and the service is healthy.
	_, _ = orch.Queries().CreateDeployment(ctx, db.CreateDeploymentParams{
		ID: "dep-ph-1", ServiceID: srv.ID, CommitHash: "abc", CommitMessage: "m", Branch: "main",
		Author: "a", Status: "live", Steps: "[]", Logs: "",
	})
	_ = orch.Queries().UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: srv.ID, Status: "healthy"})

	patch := func(body map[string]string) {
		t.Helper()
		raw, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/services/"+srv.ID, bytes.NewReader(raw)))
		if rec.Code != http.StatusOK {
			t.Fatalf("PATCH %v = %d: %s", body, rec.Code, rec.Body.String())
		}
	}

	// Adding a domain tells the node about it, with no deploy.
	rec := httptest.NewRecorder()
	raw, _ := json.Marshal(map[string]any{"domain": "extra.example.com", "port": 8080})
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/domains", bytes.NewReader(raw)))
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("add domain = %d: %s", rec.Code, rec.Body.String())
	}
	log.waitFor(t, "placeholder list with the new domain", func(a []string) bool {
		return strings.Contains(lastWithPrefix(a, "sync-placeholders:"), "extra.example.com")
	})

	// Stopping removes the service's own routes (an empty domain list) so the domains fall back to
	// the placeholder, which still lists them.
	patch(map[string]string{"action": "stop"})
	got := log.waitFor(t, "route removal on stop", func(a []string) bool {
		r := lastWithPrefix(a, "sync-routes:")
		return r != "" && !strings.Contains(r, "shop.example.com")
	})
	if !strings.Contains(lastWithPrefix(got, "sync-routes:"), `"serviceName":"shop"`) {
		t.Errorf("route removal does not name the service: %s", lastWithPrefix(got, "sync-routes:"))
	}

	log.waitFor(t, "placeholder list marking the domain stopped", func(a []string) bool {
		p := lastWithPrefix(a, "sync-placeholders:")
		return strings.Contains(p, `"stopped":[`) && strings.Contains(p[strings.Index(p, `"stopped":[`):], "shop.example.com")
	})

	// Starting puts them back.
	patch(map[string]string{"action": "start"})
	log.waitFor(t, "routes restored on start", func(a []string) bool {
		return strings.Contains(lastWithPrefix(a, "sync-routes:"), "shop.example.com")
	})

	// Deleting the service drops its domains from the placeholder list.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/services/"+srv.ID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete = %d: %s", rec.Code, rec.Body.String())
	}
	log.waitFor(t, "placeholder list without the deleted service", func(a []string) bool {
		p := lastWithPrefix(a, "sync-placeholders:")
		return p != "" && !strings.Contains(p, "shop.example.com") && !strings.Contains(p, "extra.example.com")
	})
}

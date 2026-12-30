package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

type uninstallFixture struct {
	t      *testing.T
	orch   *orchestrator.Orchestrator
	router http.Handler
}

func newUninstallFixture(t *testing.T) *uninstallFixture {
	t.Helper()
	database, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := storetest.Migrate(database); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(database, events.NewBus(), "", "tako-master-01")
	if _, err := testutil.RegisterNode(orch, context.Background(), &takov1.RegisterNodeRequest{NodeId: "w1", Name: "w1"}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_, _ = orch.Queries().CreateProject(ctx, db.CreateProjectParams{ID: "p1", Name: "P", Slug: "p", Environment: "production", Tags: "[]"})
	_, err = orch.Queries().CreateService(ctx, db.CreateServiceParams{ID: "s1", ProjectID: "p1", Name: "web", Slug: "web", Type: "app", Image: "nginx", Status: "healthy", NodeID: "w1", Ports: "[80]", Replicas: 1})
	if err != nil {
		t.Fatal(err)
	}
	return &uninstallFixture{t: t, orch: orch, router: newTestRouter(t, database, orch)}
}

// connectAgent registers a fake agent stream that records the task and answers with success/failure.
func (f *uninstallFixture) connectAgent(success bool) chan *takov1.ContainerActionRequest {
	taskCh := make(chan *takov1.MasterTask, 4)
	sess := f.orch.RegisterAgentSession("w1", taskCh)
	got := make(chan *takov1.ContainerActionRequest, 1)
	go func() {
		for task := range taskCh {
			got <- task.GetContainerAction()
			sess.HandleResult(&takov1.AgentTaskResult{
				TaskId: task.GetTaskId(), NodeId: "w1",
				Result: &takov1.AgentTaskResult_ContainerActionResult{ContainerActionResult: &takov1.ContainerActionResponse{Success: success, Message: "msg"}},
			})
		}
	}()
	f.t.Cleanup(func() { close(taskCh) })
	return got
}

func (f *uninstallFixture) delete(query string) int {
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/nodes/w1"+query, nil))
	return rec.Code
}

func (f *uninstallFixture) nodeExists() bool {
	_, err := f.orch.Queries().GetNodeByID(context.Background(), "w1")
	return err == nil
}

func TestUninstallNodeRefusedWhenAgentOfflineAndChangesNothing(t *testing.T) {
	f := newUninstallFixture(t)
	if code := f.delete("?uninstall=true"); code != http.StatusConflict {
		t.Fatalf("expected 409 for an offline agent, got %d", code)
	}
	if !f.nodeExists() {
		t.Fatal("node must remain when the remote uninstall cannot run")
	}
}

func TestUninstallNodeDispatchesThenRemovesNodeAndServices(t *testing.T) {
	for _, tc := range []struct{ query, scope string }{
		{"?uninstall=true", "keep-data"},
		{"?uninstall=true&purge=true", "purge"},
	} {
		f := newUninstallFixture(t)
		got := f.connectAgent(true)
		if code := f.delete(tc.query); code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", tc.query, code)
		}
		req := <-got
		if req.GetAction() != "uninstall-node" || req.GetContainerId() != tc.scope {
			t.Fatalf("%s: agent got %q/%q, want uninstall-node/%s", tc.query, req.GetAction(), req.GetContainerId(), tc.scope)
		}
		if f.nodeExists() {
			t.Fatalf("%s: node row must be gone after a successful uninstall", tc.query)
		}
		if _, err := f.orch.Queries().GetServiceByID(context.Background(), "s1"); err == nil {
			t.Fatalf("%s: services hosted on the node must be removed with it", tc.query)
		}
	}
}

func TestUninstallNodeAgentFailureLeavesNodeIntact(t *testing.T) {
	f := newUninstallFixture(t)
	f.connectAgent(false)
	if code := f.delete("?uninstall=true"); code != http.StatusBadGateway {
		t.Fatalf("expected 502 when the agent rejects the uninstall, got %d", code)
	}
	if !f.nodeExists() {
		t.Fatal("node must remain when the agent could not start the uninstall")
	}
	if _, err := f.orch.Queries().GetServiceByID(context.Background(), "s1"); err != nil {
		t.Fatal("services must remain when the uninstall failed")
	}
}

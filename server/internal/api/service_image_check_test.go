package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/api"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestServiceImageCheck(t *testing.T) {
	router, orch := setupTestRouter(t)
	ctx := context.Background()
	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "img-node", Name: "img-node"}); err != nil {
		t.Fatal(err)
	}
	create := func(p orchestrator.CreateServiceParams) string {
		p.ProjectID, p.NodeID, p.Slug = "proj-finance", "img-node", p.Name
		srv, err := orch.CreateService(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		return srv.ID
	}
	vault := create(orchestrator.CreateServiceParams{Name: "vault", Image: "ghcr.io/acme/vault:1"})
	pinned := create(orchestrator.CreateServiceParams{Name: "pinned", Image: "nginx@sha256:" + strings.Repeat("a", 64)})
	git := create(orchestrator.CreateServiceParams{Name: "git", Repository: "https://github.com/acme/app"})

	check := func(id string) (int, orchestrator.ImageCheck) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/services/"+id+"/image-check", nil))
		var c orchestrator.ImageCheck
		_ = json.NewDecoder(rec.Body).Decode(&c)
		return rec.Code, c
	}
	stored := func() *orchestrator.ImageCheck {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/services/"+vault, nil))
		var s api.ServiceResponse
		if err := json.NewDecoder(rec.Body).Decode(&s); err != nil {
			t.Fatal(err)
		}
		return s.ImageCheck
	}

	for name, id := range map[string]string{"git": git, "digest-pinned": pinned} {
		if code, _ := check(id); code != http.StatusBadRequest {
			t.Fatalf("%s service: got %d, want 400", name, code)
		}
	}

	// Without an agent the check fails, says so, and is remembered.
	if code, c := check(vault); code != http.StatusOK || c.Error == "" || c.UpdateAvailable {
		t.Fatalf("offline node: %d %+v", code, c)
	}
	if s := stored(); s == nil || s.Error == "" {
		t.Fatalf("a failed check must stay visible, got %+v", s)
	}

	tasks := make(chan *takov1.MasterTask, 1)
	sess := orch.RegisterAgentSession("img-node", tasks)
	reply := `{"runningDigest":"sha256:old","latestDigest":"sha256:new","upToDate":false}`
	go func() {
		for task := range tasks {
			action := task.GetContainerAction().GetAction()
			ok := strings.HasPrefix(action, "image-check:") && strings.Contains(action, "ghcr.io/acme/vault:1") && strings.Contains(action, vault)
			sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.TaskId, Result: &takov1.AgentTaskResult_ContainerActionResult{
				ContainerActionResult: &takov1.ContainerActionResponse{Success: ok, Message: reply},
			}})
		}
	}()
	defer close(tasks)

	if code, c := check(vault); code != http.StatusOK || !c.UpdateAvailable || c.Error != "" || c.LatestDigest != "sha256:new" || c.CheckedAt == "" {
		t.Fatalf("newer digest: %d %+v", code, c)
	}
	if s := stored(); s == nil || !s.UpdateAvailable {
		t.Fatalf("the service must carry the result, got %+v", s)
	}

	// A result for another image says nothing about the one configured now.
	if _, err := orch.DB().Exec("UPDATE services SET image = 'ghcr.io/acme/vault:2' WHERE id = ?", vault); err != nil {
		t.Fatal(err)
	}
	if s := stored(); s != nil {
		t.Fatalf("a check of the previous image must not be shown, got %+v", s)
	}
}

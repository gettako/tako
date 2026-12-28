package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestComposeVolumesComeFromTheNode(t *testing.T) {
	router, orch := setupTestRouter(t)
	ctx := context.Background()
	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "vol-node", Name: "vol-node"}); err != nil {
		t.Fatal(err)
	}
	create := func(p orchestrator.CreateServiceParams) string {
		p.ProjectID, p.NodeID, p.Slug = "proj-finance", "vol-node", p.Name
		srv, err := orch.CreateService(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		return srv.ID
	}
	stack := create(orchestrator.CreateServiceParams{Name: "stack", Type: "compose", ComposeFile: "services:\n  web:\n    image: nginx:1\n"})
	image := create(orchestrator.CreateServiceParams{Name: "image", Image: "nginx:1"})
	check := func(id string, code int, want string) {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/services/"+id+"/volumes", nil))
		if rec.Code != code || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("got %d %s, want %d with %s", rec.Code, rec.Body, code, want)
		}
	}
	check("nope", http.StatusNotFound, "")
	check(image, http.StatusBadRequest, "Compose")
	check(stack, http.StatusBadGateway, "") // no agent: not an empty list

	tasks := make(chan *takov1.MasterTask, 1)
	sess := orch.RegisterAgentSession("vol-node", tasks)
	defer close(tasks)
	answer := &takov1.ContainerActionResponse{Success: true, Message: `[{"service":"web","type":"volume","name":"stack_data","target":"/data","sizeBytes":0}]`}
	go func() {
		for task := range tasks {
			if a := task.GetContainerAction(); a.GetAction() != "compose-volumes" || a.GetContainerId() != "tako-app-stack" {
				t.Errorf("asked for %v", a)
			}
			sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.TaskId, Result: &takov1.AgentTaskResult_ContainerActionResult{ContainerActionResult: answer}})
		}
	}()
	check(stack, http.StatusOK, `"sizeBytes":0`)
	answer = &takov1.ContainerActionResponse{Success: true, Message: "[]"}
	check(stack, http.StatusOK, "[]")
	answer = &takov1.ContainerActionResponse{Message: "unsupported action: compose-volumes"}
	check(stack, http.StatusBadGateway, "too old")
}

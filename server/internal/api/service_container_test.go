package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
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

const composeForScope = `services:
  app:
    image: app
  siakad:
    image: app
`

func TestResolveServiceContainer(t *testing.T) {
	compose := db.Service{Slug: "stack", ComposeFile: composeForScope}
	plain := db.Service{Slug: "web"}

	cases := []struct {
		name      string
		srv       db.Service
		requested string
		want      string
		wantErr   bool
	}{
		{"default", compose, "", "tako-app-stack", false},
		{"compose service name", compose, "siakad", "compose:stack/siakad", false},
		{"compose service named like main", compose, "app", "compose:stack/app", false},
		{"full container name still works", compose, "tako-app-stack-app-1", "tako-app-stack-app-1", false},
		{"custom container_name service resolves by service", compose, "app", "compose:stack/app", false},
		{"unknown compose service", compose, "postgres", "", true},
		{"other service's container", compose, "tako-app-other-app-1", "", true},
		{"non compose keeps legacy names", plain, "tako-app-web", "tako-app-web", false},
		{"non compose rejects bare names", plain, "app", "", true},
	}
	for _, tc := range cases {
		got, err := resolveServiceContainer(tc.srv, tc.requested)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("%s: resolveServiceContainer(%q) = (%q, %v), want (%q, err=%v)", tc.name, tc.requested, got, err, tc.want, tc.wantErr)
		}
	}
}

// A Compose service name sent by the console reaches the agent as compose:<slug>/<service>,
// for exec and logs alike, and names outside the stack are rejected before any dispatch.
func TestComposeContainerRequests(t *testing.T) {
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

	_, _ = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "node-cc", Name: "node-cc", IpAddress: "10.0.0.61"})
	taskChan := make(chan *takov1.MasterTask, 10)
	sess := orch.RegisterAgentSession("node-cc", taskChan)
	defer orch.UnregisterAgentSession("node-cc")

	var mu sync.Mutex
	var execTargets, logTargets []string
	var logTails []int32
	logsAnswer := map[string]*takov1.ContainerLogsResponse{
		"compose:stack/app":    {Logs: "hello"},
		"compose:stack/siakad": {Error: "no such container"},
	}
	go func() {
		for task := range taskChan {
			mu.Lock()
			if ex := task.GetExec(); ex != nil {
				execTargets = append(execTargets, ex.GetContainerId())
			}
			if lg := task.GetContainerLogs(); lg != nil {
				logTargets = append(logTargets, lg.GetContainerId())
				logTails = append(logTails, lg.GetTailLines())
				sess.HandleResult(&takov1.AgentTaskResult{
					TaskId: task.GetTaskId(),
					Result: &takov1.AgentTaskResult_ContainerLogsResult{
						ContainerLogsResult: logsAnswer[lg.GetContainerId()],
					},
				})
			}
			mu.Unlock()
		}
	}()

	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "proj-cc", NodeID: "node-cc", Name: "Stack", Slug: "stack", Type: "app", ComposeFile: composeForScope,
	})
	if err != nil {
		t.Fatal(err)
	}

	exec := func(container string) int {
		body, _ := json.Marshal(map[string]string{"command": "ls", "containerName": container})
		reqCtx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/exec", bytes.NewReader(body)).WithContext(reqCtx))
		return rec.Code
	}
	if code := exec("siakad"); code != http.StatusOK {
		t.Fatalf("exec on a compose service name: got %d", code)
	}
	if code := exec("postgres"); code != http.StatusForbidden {
		t.Fatalf("exec outside the stack: got %d, want 403", code)
	}

	for _, c := range []struct {
		query string
		code  int
		body  string
	}{
		{"containerName=app&tail=50", http.StatusOK, "hello"},
		{"containerName=app", http.StatusOK, "hello"},
		{"containerName=siakad", http.StatusBadGateway, "no such container"}, // not an empty log
		{"containerName=postgres", http.StatusForbidden, ""},
		{"containerName=app&tail=0", http.StatusBadRequest, "tail"},
		{"containerName=app&tail=5000", http.StatusBadRequest, "tail"},
		{"containerName=app&tail=x", http.StatusBadRequest, "tail"},
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID+"/container-logs?"+c.query, nil))
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.body) {
			t.Fatalf("logs with %s: got %d %s, want %d", c.query, rec.Code, rec.Body.String(), c.code)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(execTargets) != 1 || execTargets[0] != "compose:stack/siakad" {
		t.Fatalf("exec reached the agent as %v", execTargets)
	}
	if want := []string{"compose:stack/app", "compose:stack/app", "compose:stack/siakad"}; !slices.Equal(logTargets, want) {
		t.Fatalf("logs reached the agent as %v", logTargets)
	}
	if want := []int32{50, 100, 100}; !slices.Equal(logTails, want) {
		t.Fatalf("tails reached the agent as %v", logTails)
	}
}

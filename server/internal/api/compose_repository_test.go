package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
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

// #401: a stack whose compose file is only in its repository offers its running services as domain
// targets, and the chosen one is stored and sent to the agent.
func TestDomainTargetsOfAComposeStackFromARepository(t *testing.T) {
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
	if _, err := testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "n", Name: "n", IpAddress: "10.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		NodeID: "n", Name: "League", Slug: "league", Type: "docker-compose", Repository: "https://github.com/acme/league", Ports: []int32{8000},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbConn.Exec("UPDATE services SET status = 'healthy' WHERE id = ?", srv.ID); err != nil {
		t.Fatal(err)
	}
	box := func(name, service string, ports ...int32) *takov1.ContainerTelemetry {
		return &takov1.ContainerTelemetry{Name: name, ServiceSlug: "league", State: "running", ComposeService: service, ExposedPorts: ports}
	}
	if _, err := orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "n", IngressStatus: "running", Containers: []*takov1.ContainerTelemetry{
		box("tako-app-league-app-1", "app", 80, 8000), box("tako-app-league-app-2", "app", 80, 8000), box("tako-app-league-worker-1", "worker"),
	}}); err != nil {
		t.Fatal(err)
	}

	tasks := make(chan *takov1.MasterTask, 20)
	sess := orch.RegisterAgentSession("n", tasks)
	defer orch.UnregisterAgentSession("n")
	synced := make(chan string, 20)
	go func() {
		for task := range tasks {
			action := task.GetContainerAction()
			if action == nil {
				continue
			}
			if raw, ok := strings.CutPrefix(action.GetAction(), "sync-routes:"); ok {
				synced <- raw
			}
			sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.GetTaskId(), Result: &takov1.AgentTaskResult_ContainerActionResult{
				ContainerActionResult: &takov1.ContainerActionResponse{Success: true},
			}})
		}
	}()

	call := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, "/api/v1/services"+path, strings.NewReader(body)))
		return rec
	}
	want := []ComposeServiceResponse{{Name: "app", Ports: []int{80, 8000}}, {Name: "worker", Ports: []int{}}}
	var one ServiceResponse
	var list []ServiceResponse
	if err := json.Unmarshal(call(http.MethodGet, "/"+srv.ID, "").Body.Bytes(), &one); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(call(http.MethodGet, "", "").Body.Bytes(), &list); err != nil || len(list) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if !reflect.DeepEqual(one.ComposeServices, want) || !reflect.DeepEqual(list[0].ComposeServices, want) {
		t.Errorf("compose services = %+v and %+v, want %+v", one.ComposeServices, list[0].ComposeServices, want)
	}

	rec := call(http.MethodPatch, "/"+srv.ID, `{"domains":[{"domain":"league.example.com","port":8000,"isPrimary":true,"targetService":"app"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH = %d %s", rec.Code, rec.Body)
	}
	stored, err := orch.Queries().ListServiceDomains(ctx, srv.ID)
	if err != nil || len(stored) != 1 || stored[0].TargetService != "app" || stored[0].Port != 8000 {
		t.Fatalf("stored domains = %+v, %v", stored, err)
	}
	select {
	case raw := <-synced:
		if !strings.Contains(raw, `"routes":[{"targetService":"app","targetPort":8000,"domains":["league.example.com"`) {
			t.Errorf("routes sent = %s", raw)
		}
	default:
		t.Error("no routes were sent to the agent")
	}
}

// #401: the terminal and logs name containers the same way as the domain dialog.
func TestResolveServiceContainerOfARepositoryStack(t *testing.T) {
	srv := db.Service{Slug: "league", Type: "docker-compose", Repository: "https://github.com/acme/league"}
	for requested, want := range map[string]string{
		"":                      "tako-app-league",
		"app":                   "compose:league/app",
		"league-app":            "compose:league/league-app",
		"tako-app-league-app-1": "tako-app-league-app-1",
		"tako-app-other-app-1":  "",
		"other/app":             "",
	} {
		if got, err := resolveServiceContainer(srv, requested); got != want || (err != nil) != (want == "") {
			t.Errorf("resolveServiceContainer(%q) = %q, %v, want %q", requested, got, err, want)
		}
	}
}

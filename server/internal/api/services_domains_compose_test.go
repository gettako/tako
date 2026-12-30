package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

const stackCompose = `services:
  app:
    image: app
    expose: ["3000"]
  worker:
    image: app
  pgbouncer:
    image: pgbouncer
    ports: ["6432:6432"]
`

func TestComposeDomains_TargetServicePerDomain(t *testing.T) {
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

	_, _ = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "node-cd", Name: "node-cd", IpAddress: "10.0.0.60"})
	taskChan := make(chan *takov1.MasterTask, 10)
	sess := orch.RegisterAgentSession("node-cd", taskChan)
	defer orch.UnregisterAgentSession("node-cd")

	var mu sync.Mutex
	var actions []string
	go func() {
		for task := range taskChan {
			if ca := task.GetContainerAction(); ca != nil {
				mu.Lock()
				actions = append(actions, ca.GetAction())
				mu.Unlock()
				sess.HandleResult(&takov1.AgentTaskResult{
					TaskId: task.GetTaskId(),
					Result: &takov1.AgentTaskResult_ContainerActionResult{
						ContainerActionResult: &takov1.ContainerActionResponse{Success: true, Message: "ok"},
					},
				})
			}
		}
	}()

	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "proj-cd", NodeID: "node-cd", Name: "Stack", Slug: "stack", Type: "app", ComposeFile: stackCompose,
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = orch.Queries().UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: srv.ID, Status: "healthy"})

	post := func(body map[string]any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/services/"+srv.ID+"/domains", bytes.NewReader(b)))
		return rec
	}

	// A Compose domain must name a service that exists in the compose file.
	if rec := post(map[string]any{"domain": "a.example.com", "port": 3000}); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "targetService is required") {
		t.Fatalf("missing target: got %d %s", rec.Code, rec.Body.String())
	}
	if rec := post(map[string]any{"domain": "a.example.com", "port": 3000, "targetService": "nope"}); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `not found; available`) {
		t.Fatalf("unknown target: got %d %s", rec.Code, rec.Body.String())
	}

	// Two domains of one stack go to different services and ports.
	if rec := post(map[string]any{"domain": "siakad.example.com", "port": 3000, "targetService": "app"}); rec.Code != http.StatusCreated {
		t.Fatalf("siakad: %d %s", rec.Code, rec.Body.String())
	}
	if rec := post(map[string]any{"domain": "spmb.example.com", "port": 4000, "targetService": "worker"}); rec.Code != http.StatusCreated {
		t.Fatalf("spmb: %d %s", rec.Code, rec.Body.String())
	}

	mu.Lock()
	last := actions[len(actions)-1]
	mu.Unlock()
	var payload orchestrator.ServiceRouteSyncPayload
	if err := json.Unmarshal([]byte(strings.TrimPrefix(last, "sync-routes:")), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Routes) != 2 {
		t.Fatalf("want 2 routes, got %+v", payload.Routes)
	}
	got := map[string]orchestrator.ComposeRoute{}
	for _, r := range payload.Routes {
		got[r.TargetService] = r
	}
	if r := got["app"]; r.TargetPort != 3000 || r.Domains[0] != "siakad.example.com" {
		t.Fatalf("app route wrong: %+v", r)
	}
	if r := got["worker"]; r.TargetPort != 4000 || r.Domains[0] != "spmb.example.com" {
		t.Fatalf("worker route wrong: %+v", r)
	}

	// The listing returns the target.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/services/"+srv.ID+"/domains", nil))
	if !strings.Contains(rec.Body.String(), `"targetService":"worker"`) {
		t.Fatalf("list lacks targetService: %s", rec.Body.String())
	}

	// The services list carries the same details, so the console does not guess ports and targets.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/services", nil))
	var listed []ServiceResponse
	_ = json.NewDecoder(rec.Body).Decode(&listed)
	found := false
	for _, sv := range listed {
		if sv.ID != srv.ID {
			continue
		}
		for _, d := range sv.DomainDetails {
			if d.Domain == "spmb.example.com" && d.TargetService == "worker" && d.Port == 4000 {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("services list must include domainDetails with target and port: %s", rec.Body.String())
	}

	// A non-Compose service rejects a target and keeps its single-target payload.
	plain, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "proj-cd", NodeID: "node-cd", Name: "Plain", Slug: "plain", Type: "app", Image: "nginx", Ports: []int32{80},
	})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"domain": "p.example.com", "targetService": "app"})
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/services/"+plain.ID+"/domains", bytes.NewReader(b)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("non-compose with target: got %d", rec.Code)
	}
}

func TestComposeInlineDomainAtCreation(t *testing.T) {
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
	_, _ = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "node-ci", Name: "node-ci", IpAddress: "10.0.0.61"})
	_, _ = orch.Queries().CreateProject(ctx, db.CreateProjectParams{ID: "proj-ci", Name: "ci", Slug: "ci", Environment: "production"})

	create := func(slug, compose string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{
			"projectId": "proj-ci", "nodeId": "node-ci", "name": slug, "slug": slug, "type": "app",
			"composeFile": compose, "domains": []string{slug + ".example.com"},
		})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/services", bytes.NewReader(body)))
		return rec
	}

	// Several compose services: the domain has no way to say which one answers, so it is refused
	// and nothing is created.
	rec := create("many", stackCompose)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "targetService") {
		t.Fatalf("ambiguous stack: %d %s", rec.Code, rec.Body.String())
	}
	if all, _ := orch.Queries().ListAllServices(ctx); len(all) != 0 {
		t.Fatalf("a refused create left %d services behind", len(all))
	}

	// One compose service: it is the only possible target and is stored with the domain.
	rec = create("single", "services:\n  web:\n    image: nginx\n    expose: [\"8080\"]\n")
	if rec.Code != http.StatusCreated {
		t.Fatalf("single-service stack: %d %s", rec.Code, rec.Body.String())
	}
	all, _ := orch.Queries().ListAllServices(ctx)
	if len(all) != 1 {
		t.Fatalf("services = %d", len(all))
	}
	doms, _ := orch.Queries().ListServiceDomains(ctx, all[0].ID)
	if len(doms) != 1 || doms[0].TargetService != "web" {
		t.Fatalf("domain target = %+v", doms)
	}
}

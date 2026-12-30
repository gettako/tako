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
	"golang.org/x/crypto/bcrypt"
)

func TestServiceDomainAuth(t *testing.T) {
	ctx := context.Background()
	conn, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := storetest.Migrate(conn); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(conn, events.NewBus(), "test-secret")
	router := newTestRouter(t, conn, orch)
	q := orch.Queries()
	if _, err := q.CreateProject(ctx, db.CreateProjectParams{ID: "prj", Name: "P", Slug: "p"}); err != nil {
		t.Fatal(err)
	}
	_, _ = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "node", Name: "node", IpAddress: "10.0.0.61"})
	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{ProjectID: "prj", NodeID: "node", Name: "web", Type: "app", Image: "nginx"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateServiceDomain(ctx, db.CreateServiceDomainParams{ID: "dom", ServiceID: srv.ID, Domain: "a.example.com", Ssl: 1, IsPrimary: 1, Port: 80, Path: "/", InternalPath: "/"}); err != nil {
		t.Fatal(err)
	}
	if _, err := orch.DB().Exec("UPDATE services SET status = 'healthy' WHERE id = ?", srv.ID); err != nil {
		t.Fatal(err)
	}

	call := func(method, path string, body any) (int, string) {
		raw, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/services/"+srv.ID+path, bytes.NewReader(raw)))
		return w.Code, w.Body.String()
	}
	users := func(u ...map[string]string) any { return map[string]any{"users": u} }
	stored := func() string {
		var v string
		_ = orch.DB().QueryRow("SELECT basic_auth FROM service_domains WHERE domain = 'a.example.com'").Scan(&v)
		return v
	}
	ana := map[string]string{"username": "ana", "password": "correct horse"}

	// The fake agent answers with whatever reply says and records the last route sync.
	var mu sync.Mutex
	var reply func(string) (bool, string)
	var lastSync string
	answer := func(f func(string) (bool, string)) {
		mu.Lock()
		defer mu.Unlock()
		reply = f
	}
	synced := func() string {
		mu.Lock()
		defer mu.Unlock()
		return lastSync
	}
	answer(func(string) (bool, string) { return true, "" })
	tasks := make(chan *takov1.MasterTask, 8)
	sess := orch.RegisterAgentSession("node", tasks)
	go func() {
		for task := range tasks {
			action := task.GetContainerAction().GetAction()
			mu.Lock()
			ok, msg := reply(action)
			if p, found := strings.CutPrefix(action, "sync-routes:"); found && ok {
				lastSync = p
			}
			mu.Unlock()
			sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.TaskId, Result: &takov1.AgentTaskResult_ContainerActionResult{
				ContainerActionResult: &takov1.ContainerActionResponse{Success: ok, Message: msg},
			}})
		}
	}()

	// An agent that would ignore the credentials.
	answer(func(a string) (bool, string) { return a != "domain-auth-probe", "unsupported action: " + a })
	if code, body := call("PUT", "/domains/dom/auth", users(ana)); code != http.StatusBadGateway || !strings.Contains(body, "too old") || stored() != "" {
		t.Fatalf("old agent: %d %s, stored %q", code, body, stored())
	}
	// A node that cannot write the routes.
	answer(func(a string) (bool, string) { return !strings.HasPrefix(a, "sync-routes:"), "disk full" })
	if code, body := call("PUT", "/domains/dom/auth", users(ana)); code != http.StatusBadGateway || stored() != "" {
		t.Fatalf("failed sync: %d %s, stored %q", code, body, stored())
	}

	answer(func(string) (bool, string) { return true, "" })
	for name, bad := range map[string]any{
		"no users field":            map[string]any{},
		"short password":            users(map[string]string{"username": "ana", "password": "short"}),
		"new user without password": users(map[string]string{"username": "ana"}),
		"colon in name":             users(map[string]string{"username": "a:b", "password": "correct horse"}),
		"duplicate":                 users(ana, ana),
	} {
		if code, body := call("PUT", "/domains/dom/auth", bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}

	code, body := call("PUT", "/domains/dom/auth", users(ana))
	if code != http.StatusOK || !strings.Contains(body, `"authUsers":["ana"]`) || strings.Contains(body, "$2a$") {
		t.Fatalf("protect: %d %s", code, body)
	}
	var payload struct {
		Auth map[string][]string `json:"auth"`
	}
	_ = json.Unmarshal([]byte(synced()), &payload)
	if len(payload.Auth["a.example.com"]) != 1 || len(payload.Auth["*"]) != 1 {
		t.Fatalf("agent got %v", payload.Auth)
	}
	hash := strings.TrimPrefix(payload.Auth["a.example.com"][0], "ana:")
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte("correct horse")) != nil {
		t.Fatal("the hash does not match the password")
	}

	// Adding a user keeps the stored password of the first one.
	if code, body := call("PUT", "/domains/dom/auth", users(map[string]string{"username": "ana"}, map[string]string{"username": "bob", "password": "another one"})); code != http.StatusOK || !strings.Contains(stored(), hash) {
		t.Fatalf("add user: %d %s", code, body)
	}

	// Editing the domains recreates their rows; the protection must survive.
	before := stored()
	if code, body := call("PATCH", "", map[string]any{"domains": []map[string]any{{"domain": "a.example.com", "port": 8080, "primary": true}}}); code != http.StatusOK || stored() != before {
		t.Fatalf("patch: %d %s, stored %q", code, body, stored())
	}

	if code, body := call("PUT", "/domains/a.example.com/auth", users()); code != http.StatusBadRequest {
		t.Fatalf("null users must not open the domain: %d %s", code, body)
	}
	if code, body := call("PUT", "/domains/a.example.com/auth", map[string]any{"users": []any{}}); code != http.StatusOK || stored() != "" || strings.Contains(synced(), `"auth"`) {
		t.Fatalf("open: %d %s, stored %q, synced %s", code, body, stored(), synced())
	}
}

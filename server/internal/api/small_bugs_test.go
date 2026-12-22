package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// request sends one request and returns the status and body.
func request(h http.Handler, method, path, body string) (int, string) {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, r))
	return w.Code, w.Body.String()
}

// seedService stores a node, a project and a service, all without an agent.
func seedService(t *testing.T, orch *orchestrator.Orchestrator, id string) {
	t.Helper()
	ctx := context.Background()
	q := orch.Queries()
	if _, err := q.CreateNode(ctx, db.CreateNodeParams{ID: "node-" + id, Name: "node-" + id, IpAddress: "10.0.0.1", Status: "online"}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateProject(ctx, db.CreateProjectParams{ID: "proj-" + id, Name: id, Slug: "proj-" + id, Environment: "production", Tags: "[]"}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateService(ctx, db.CreateServiceParams{ID: id, ProjectID: "proj-" + id, NodeID: "node-" + id, Name: id, Slug: id, Type: "app", Status: "stopped", Ports: "[80]"}); err != nil {
		t.Fatal(err)
	}
}

func TestDomainActionsOnMissingDomain(t *testing.T) {
	h, orch := setupTestRouter(t)
	seedService(t, orch, "svc")
	seedService(t, orch, "other")
	ctx := context.Background()
	for _, d := range []db.CreateServiceDomainParams{
		{ID: "dom-a", ServiceID: "svc", Domain: "a.example.com", IsPrimary: 1, Port: 80, Path: "/"},
		{ID: "dom-b", ServiceID: "other", Domain: "b.example.com", IsPrimary: 1, Port: 80, Path: "/"},
	} {
		if _, err := orch.Queries().CreateServiceDomain(ctx, d); err != nil {
			t.Fatal(err)
		}
	}

	for _, id := range []string{"dom-none", "dom-b"} {
		if code, body := request(h, http.MethodDelete, "/api/v1/services/svc/domains/"+id, ""); code != http.StatusNotFound {
			t.Errorf("delete %s = %d %s, want 404", id, code, body)
		}
		if code, body := request(h, http.MethodPatch, "/api/v1/services/svc/domains/"+id+"/primary", ""); code != http.StatusNotFound {
			t.Errorf("set primary %s = %d %s, want 404", id, code, body)
		}
	}
	for _, id := range []string{"svc", "other"} {
		domains, err := orch.Queries().ListServiceDomains(ctx, id)
		if err != nil || len(domains) != 1 || domains[0].IsPrimary != 1 {
			t.Errorf("domains of %s changed: %+v %v", id, domains, err)
		}
	}
}

func TestAccessLogs(t *testing.T) {
	t.Setenv("TAKO_TRAEFIK_ACCESS_LOG", filepath.Join(t.TempDir(), "missing.log"))
	h, orch := setupTestRouter(t)
	for id, lines := range map[string][]string{
		"one": {"10:00:01", "10:00:03"},
		"two": {"10:00:02", "10:00:04"},
	} {
		seedService(t, orch, id)
		var logs []string
		for _, at := range lines {
			logs = append(logs, `{"StartUTC":"2026-12-22T`+at+`Z","ClientHost":"203.0.113.9","RequestMethod":"GET","RequestPath":"/`+at+`","DownstreamStatus":200,"RouterName":"`+id+`@file","ServiceURL":"http://10.9.9.9:80","request_Authorization":"Bearer hidden"}`)
		}
		tasks := make(chan *takov1.MasterTask, 4)
		sess := orch.RegisterAgentSession("node-"+id, tasks)
		done := make(chan struct{})
		go func() {
			defer close(done)
			for task := range tasks {
				if task.GetContainerLogs() == nil {
					continue
				}
				sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.GetTaskId(), Result: &takov1.AgentTaskResult_ContainerLogsResult{
					ContainerLogsResult: &takov1.ContainerLogsResponse{Logs: strings.Join(logs, "\n")},
				}})
			}
		}()
		t.Cleanup(func() {
			orch.UnregisterAgentSession("node-" + id)
			close(tasks)
			<-done
		})
	}

	code, body := request(h, http.MethodGet, "/api/v1/ingress/access-logs?limit=3", "")
	var entries []struct{ Path string }
	if err := json.Unmarshal([]byte(body), &entries); code != http.StatusOK || err != nil {
		t.Fatalf("access logs = %d %s %v", code, body, err)
	}
	var paths []string
	for _, e := range entries {
		paths = append(paths, e.Path)
	}
	if got := strings.Join(paths, " "); got != "/10:00:04 /10:00:03 /10:00:02" {
		t.Errorf("paths = %q, want the newest of both nodes", got)
	}
	for _, leak := range []string{"rawJson", "10.9.9.9", "hidden"} {
		if strings.Contains(body, leak) {
			t.Errorf("response contains %q: %s", leak, body)
		}
	}

	if code, body := request(h, http.MethodGet, "/api/v1/ingress/access-logs?serviceId=gone", ""); code != http.StatusNotFound {
		t.Errorf("unknown service = %d %s, want 404", code, body)
	}
}

func TestMetricsDoNotInventValues(t *testing.T) {
	h, orch := setupTestRouter(t)
	if code, body := request(h, http.MethodGet, "/api/v1/metrics?range=2h", ""); code != http.StatusBadRequest {
		t.Errorf("unknown range = %d %s, want 400", code, body)
	}
	if _, err := orch.DB().Exec("INSERT INTO node_metrics (node_id, memory_used_mb, disk_used_gb) VALUES ('n', 4096, 50)"); err != nil {
		t.Fatal(err)
	}
	code, body := request(h, http.MethodGet, "/api/v1/metrics?range=1h", "")
	if code != http.StatusOK || !strings.Contains(body, `"memory":4096`) || strings.Contains(body, "Percent") {
		t.Errorf("metrics without totals = %d %s, want usage without percentages", code, body)
	}

	if _, err := orch.DB().Exec("DROP TABLE node_metrics"); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"range=1h", "range=1h&nodeId=n"} {
		if code, body := request(h, http.MethodGet, "/api/v1/metrics?"+query, ""); code != http.StatusInternalServerError {
			t.Errorf("metrics?%s with a broken database = %d %s, want 500", query, code, body)
		}
	}
}

func TestProjectFieldRules(t *testing.T) {
	h, orch := setupTestRouter(t)
	for _, body := range []string{
		`{"name":"P","slug":"Has Space"}`,
		`{"name":"P","slug":"two--hyphens"}`,
		`{"name":"P","slug":"` + strings.Repeat("a", 64) + `"}`,
		`{"name":"P","slug":"ok","environment":"moon"}`,
		`{"name":"!!!"}`,
	} {
		if code, res := request(h, http.MethodPost, "/api/v1/projects", body); code != http.StatusBadRequest {
			t.Errorf("create %s = %d %s, want 400", body, code, res)
		}
	}
	if code, res := request(h, http.MethodPost, "/api/v1/projects", `{"name":"My Shop!"}`); code != http.StatusCreated || !strings.Contains(res, `"slug":"my-shop"`) {
		t.Errorf("create without a slug = %d %s, want my-shop", code, res)
	}

	if _, err := orch.Queries().CreateProject(context.Background(), db.CreateProjectParams{ID: "old", Name: "Old", Slug: "Old One", Environment: "qa", Tags: "[]"}); err != nil {
		t.Fatal(err)
	}
	if code, res := request(h, http.MethodPatch, "/api/v1/projects/old", `{"name":"Renamed","slug":"Old One","environment":"qa"}`); code != http.StatusOK {
		t.Errorf("rename of a project with older values = %d %s, want 200", code, res)
	}
	if code, res := request(h, http.MethodPatch, "/api/v1/projects/old", `{"slug":"my-shop"}`); code != http.StatusConflict {
		t.Errorf("taken slug = %d %s, want 409", code, res)
	}
	if code, res := request(h, http.MethodPatch, "/api/v1/projects/old", `{"environment":"moon"}`); code != http.StatusBadRequest {
		t.Errorf("bad environment = %d %s, want 400", code, res)
	}
}

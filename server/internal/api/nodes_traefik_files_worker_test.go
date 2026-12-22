package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	dbStore "gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// workerTraefikAgent answers traefik-files actions from files, and refuses every other action and
// operation, as a real agent does.
func workerTraefikAgent(files map[string]string) func(action string) (bool, string) {
	return func(action string) (bool, string) {
		raw, ok := strings.CutPrefix(action, "traefik-files:")
		if !ok {
			return false, "unsupported action: " + action
		}
		var req struct{ Op, Name, Content string }
		if err := json.Unmarshal([]byte(raw), &req); err != nil {
			return false, "invalid traefik-files payload"
		}
		type file struct {
			Name      string `json:"name"`
			Size      int    `json:"size"`
			UpdatedAt string `json:"updatedAt"`
			Content   string `json:"content,omitempty"`
		}
		res := struct {
			Files   []file `json:"files"`
			Missing bool   `json:"missing,omitempty"`
		}{Files: []file{}}
		content, exists := files[req.Name]
		switch req.Op {
		case "list":
			for name, content := range files {
				res.Files = append(res.Files, file{Name: name, Size: len(content), UpdatedAt: "2026-12-22T10:00:00Z"})
			}
		case "write":
			files[req.Name], content, exists = req.Content, req.Content, true
			res.Files = append(res.Files, file{req.Name, len(content), "2026-12-22T11:00:00Z", content})
		case "read":
			if res.Missing = !exists; exists {
				res.Files = append(res.Files, file{req.Name, len(content), "2026-12-22T10:00:00Z", content})
			}
		case "delete":
			res.Missing = !exists
			delete(files, req.Name)
		default:
			return false, "unknown traefik-files operation"
		}
		out, _ := json.Marshal(res)
		return true, string(out)
	}
}

func newWorkerFilesTest(t *testing.T, answer func(action string) (bool, string)) (*orchestrator.Orchestrator, func(method, path, body string) *httptest.ResponseRecorder) {
	t.Helper()
	db, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := store.Migrate(db); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(db, events.NewBus(), "test-secret")
	router := newTestRouter(t, db, orch)
	if _, err := testutil.RegisterNode(orch, context.Background(), &takov1.RegisterNodeRequest{NodeId: "node-worker", Name: "worker", Role: "worker"}); err != nil {
		t.Fatal(err)
	}
	// With a console domain the master has a tako.yml, which is not the worker's.
	if _, err := orch.Queries().SetSetting(context.Background(), dbStore.SetSettingParams{Key: "domain_settings", Value: `{"domain":"console.example.com"}`}); err != nil {
		t.Fatal(err)
	}
	if answer != nil {
		tasks := make(chan *takov1.MasterTask, 4)
		sess := orch.RegisterAgentSession("node-worker", tasks)
		done := make(chan struct{})
		t.Cleanup(func() { orch.UnregisterAgentSession("node-worker"); close(done) })
		go func() {
			for {
				select {
				case <-done:
					return
				case task := <-tasks:
					ok, msg := answer(task.GetContainerAction().GetAction())
					sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.GetTaskId(), Result: &takov1.AgentTaskResult_ContainerActionResult{
						ContainerActionResult: &takov1.ContainerActionResponse{Success: ok, Message: msg},
					}})
				}
			}
		}()
	}
	return orch, func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v1/nodes/node-worker/traefik/files"+path, strings.NewReader(body))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
}

// Regression test for #255: the files of a worker were read from and written to the master's disk.
func TestWorkerTraefikFilesLiveOnTheWorker(t *testing.T) {
	files := map[string]string{"web.yml": "http: {}\n", "traefik.yml": "api: {}\n"}
	orch, do := newWorkerFilesTest(t, workerTraefikAgent(files))

	w := do(http.MethodGet, "", "")
	var list []TraefikConfigFile
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	if len(list) != 2 || list[0].Name != "traefik.yml" || list[1].Name != "web.yml" {
		t.Fatalf("expected the worker's own files, got %+v", list)
	}
	if want := (TraefikConfigFile{Name: "web.yml", Path: "/etc/tako/traefik/dynamic/web.yml", Size: 9, UpdatedAt: "2026-12-22T10:00:00Z", IsCustom: true, Type: "yaml"}); list[1] != want {
		t.Fatalf("got %+v, want %+v", list[1], want)
	}

	var got TraefikConfigFileContent
	w = do(http.MethodGet, "/web.yml", "")
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK || got.Content != "http: {}\n" {
		t.Fatalf("read: %d %s", w.Code, w.Body)
	}

	w = do(http.MethodPut, "/extra.yaml", `{"content":"tcp: {}\n"}`)
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK || got.Name != "extra.yaml" || got.Content != "tcp: {}\n" {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	if files["extra.yaml"] != "tcp: {}\n" {
		t.Fatalf("the worker did not get the file: %v", files)
	}

	if w = do(http.MethodDelete, "/web.yml", ""); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if _, still := files["web.yml"]; still {
		t.Fatal("the worker still has the file")
	}
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		if w = do(method, "/web.yml", ""); w.Code != http.StatusNotFound {
			t.Fatalf("%s of a missing file: %d %s", method, w.Code, w.Body)
		}
	}
	if s, err := orch.Queries().GetSetting(context.Background(), "node_traefik_files_node-worker"); err == nil {
		t.Fatalf("files were stored on the master for the worker: %s", s.Value)
	}
}

// Regression test for #255: what the worker cannot do must be an error, not the master's files.
func TestWorkerTraefikFilesFailClearly(t *testing.T) {
	calls := []struct{ method, path, body string }{
		{http.MethodGet, "", ""}, {http.MethodGet, "/web.yml", ""},
		{http.MethodPut, "/web.yml", `{"content":"http: {}"}`}, {http.MethodDelete, "/web.yml", ""},
	}
	for _, tc := range []struct {
		name, want string
		answer     func(action string) (bool, string)
	}{
		{"offline", "offline", nil},
		{"agent too old", "Update the agent", func(a string) (bool, string) { return false, "unsupported action: " + a }},
		{"disk error", "no space left", func(string) (bool, string) { return false, "write web.yml: no space left on device" }},
		{"unreadable answer", "unexpected answer", func(string) (bool, string) { return true, "action executed successfully" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			orch, do := newWorkerFilesTest(t, tc.answer)
			for _, c := range calls {
				w := do(c.method, c.path, c.body)
				if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), tc.want) || strings.Contains(w.Body.String(), "http: {}") {
					t.Fatalf("%s %q: %d %s", c.method, c.path, w.Code, w.Body)
				}
			}
			logs, err := orch.Queries().ListAuditLogs(context.Background(), dbStore.ListAuditLogsParams{Limit: 50})
			if err != nil {
				t.Fatal(err)
			}
			for _, l := range logs {
				if strings.Contains(l.Action, "traefik_file") {
					t.Fatalf("a failed change was recorded as done: %s", l.Action)
				}
			}
		})
	}

	_, do := newWorkerFilesTest(t, workerTraefikAgent(map[string]string{}))
	for _, name := range []string{"traefik.yml", "web.toml", "web.json"} {
		if w := do(http.MethodPut, "/"+name, `{"content":"a: 1"}`); w.Code != http.StatusBadRequest {
			t.Fatalf("saving %s on a worker: %d %s", name, w.Code, w.Body)
		}
	}
}

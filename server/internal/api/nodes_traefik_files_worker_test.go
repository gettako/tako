package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	dbStore "gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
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
	if err := storetest.Migrate(db); err != nil {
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
	for _, name := range []string{"web.toml", "web.json"} {
		if w := do(http.MethodPut, "/"+name, `{"content":"a: 1"}`); w.Code != http.StatusBadRequest {
			t.Fatalf("saving %s on a worker: %d %s", name, w.Code, w.Body)
		}
	}
	// traefik.yml reaches the host of a worker in a command, which holds 64 KB of it (#393).
	big, _ := json.Marshal(map[string]string{"content": "a: " + strings.Repeat("x", 64*1024) + "\n"})
	if w := do(http.MethodPut, "/traefik.yml", string(big)); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "64 KB") {
		t.Fatalf("saving a large traefik.yml on a worker: %d %s", w.Code, w.Body)
	}

	// An agent from before #393 refuses to change traefik.yml.
	_, do = newWorkerFilesTest(t, func(action string) (bool, string) {
		return false, "traefik.yml can only be changed on the node itself"
	})
	if w := do(http.MethodPut, "/traefik.yml", `{"content":"a: 1"}`); w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "Update the agent") {
		t.Fatalf("saving traefik.yml with an old agent: %d %s", w.Code, w.Body)
	}
}

// #393: traefik.yml of a worker can be changed from the console, like the master's.
func TestWorkerTraefikYMLIsSaved(t *testing.T) {
	files := map[string]string{"traefik.yml": "api: {}\n"}
	_, do := newWorkerFilesTest(t, workerTraefikAgent(files))
	if w := do(http.MethodPut, "/traefik.yml", `{"content":"api: {}\nlog:\n  level: INFO\n"}`); w.Code != http.StatusOK {
		t.Fatalf("save = %d %s", w.Code, w.Body)
	}
	if files["traefik.yml"] != "api: {}\nlog:\n  level: INFO\n" {
		t.Fatalf("traefik.yml of the worker = %q", files["traefik.yml"])
	}
}

// #480: a file with broken YAML was stored and written to the node, and the save was reported as done.
func TestBrokenTraefikYAMLIsNotSaved(t *testing.T) {
	const good = "http:\n  routers: {}\n"
	broken := []struct{ name, content, line string }{
		{"first line", "http: a: b\n", "line 1:"},
		{"wrong indent", "http:\n  routers: {}\n   services: {}\n", "line 3:"},
		{"tab", "http:\n\trouters: {}\n", "line 2:"},
		{"key twice", "http: {}\ntcp: {}\nhttp: {}\n", "line 3:"},
	}
	valid := map[string]string{
		"empty":        "",
		"comment only": "# later\n",
		"a template":   "http:\n{{ range $i := until 2 }}\n  a{{ $i }}: b: c\n{{ end }}\n",
	}

	save := func(t *testing.T, do func(method, path, body string) *httptest.ResponseRecorder, name, content string) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(map[string]string{"content": content})
		if err != nil {
			t.Fatal(err)
		}
		return do(http.MethodPut, "/"+name, string(body))
	}
	check := func(t *testing.T, do func(method, path, body string) *httptest.ResponseRecorder, onNode func(name string) string, names ...string) {
		t.Helper()
		for _, name := range names {
			if w := save(t, do, name, good); w.Code != http.StatusOK {
				t.Fatalf("save of a valid %s = %d %s", name, w.Code, w.Body)
			}
			for _, c := range broken {
				w := save(t, do, name, c.content)
				if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), c.line) {
					t.Errorf("%s, %s: got %d %s, want 400 with %q", name, c.name, w.Code, w.Body, c.line)
				}
				if got := onNode(name); got != good {
					t.Fatalf("%s, %s: the file on the node is now %q", name, c.name, got)
				}
			}
		}
		for what, content := range valid {
			if w := save(t, do, "mine.yml", content); w.Code != http.StatusOK || onNode("mine.yml") != content {
				t.Errorf("%s: got %d %s, want it saved", what, w.Code, w.Body)
			}
		}
	}

	t.Run("worker", func(t *testing.T) {
		files := map[string]string{}
		_, do := newWorkerFilesTest(t, workerTraefikAgent(files))
		check(t, do, func(name string) string { return files[name] }, "mine.yml", "mine.yaml")
	})

	t.Run("master", func(t *testing.T) {
		previous := consoleTraefikDir
		consoleTraefikDir = t.TempDir()
		t.Cleanup(func() { consoleTraefikDir = previous })
		if err := os.Mkdir(filepath.Join(consoleTraefikDir, "dynamic"), 0o755); err != nil {
			t.Fatal(err)
		}
		orch, do := newWorkerFilesTest(t, nil)
		if _, err := orch.DB().Exec("UPDATE nodes SET role = 'leader'"); err != nil {
			t.Fatal(err)
		}
		check(t, do, func(name string) string {
			dir := filepath.Join(consoleTraefikDir, "dynamic")
			if name == "traefik.yml" {
				dir = consoleTraefikDir
			}
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}, "mine.yml", "tako.yml", "traefik.yml")
		// Traefik does not run its static file through templates.
		if w := save(t, do, "traefik.yml", "a{{ 1 }}: b: c\n"); w.Code != http.StatusBadRequest {
			t.Errorf("a template in traefik.yml = %d %s", w.Code, w.Body)
		}
	})
}

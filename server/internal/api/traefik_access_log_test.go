package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	dbStore "gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

const installedTraefikYML = `global:
  checkNewVersion: false

# How requests are logged.
accessLog:
  format: json
  filters:
    statusCodes: ["500-599"]

api:
  dashboard: false # off
`

func TestSetTraefikAccessLogYAML(t *testing.T) {
	cases := []struct {
		name, in string
		on       bool
		want     string
		changed  bool
	}{
		{"off removes only the key", installedTraefikYML, false, `global:
  checkNewVersion: false

# How requests are logged.

api:
  dashboard: false # off
`, true},
		{"off removes a flow mapping", "accessLog: {format: json}\napi: {}\n", false, "api: {}\n", true},
		{"off removes the last key", "api: {}\naccessLog:\n  format: json\n", false, "api: {}\n", true},
		{"off removes a comment inside the block", "accessLog:\n# old\n  format: json\napi: {}\n", false, "api: {}\n", true},
		{"off without the key", "api: {}\n", false, "api: {}\n", false},
		{"on keeps a log of the operator", installedTraefikYML, true, installedTraefikYML, false},
		{"on adds the key", "api: {}\n", true, "api: {}\n\naccessLog:\n  format: json\n", true},
		{"on adds it to a file without an end of line", "api: {}", true, "api: {}\n\naccessLog:\n  format: json\n", true},
		{"on adds it to an empty file", "", true, "accessLog:\n  format: json\n", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, changed, err := setTraefikAccessLogYAML(c.in, c.on)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want || changed != c.changed {
				t.Fatalf("got changed=%v\n%s\nwant changed=%v\n%s", changed, got, c.changed, c.want)
			}
		})
	}

	// What cannot be changed by the key alone is refused rather than changed in other places.
	for name, in := range map[string]string{
		"two documents":   "accessLog:\n  format: json\n---\napi: {}\n",
		"a flow document": "{api: {}}\n",
		"broken YAML":     "api: a: b\n",
	} {
		on := name == "a flow document"
		if got, _, err := setTraefikAccessLogYAML(in, on); err == nil {
			t.Errorf("%s: changed to %q without an error", name, got)
		}
	}
}

// accessLogRig is a cluster of the master and one worker whose agents answer like real ones.
type accessLogRig struct {
	t        *testing.T
	orch     *orchestrator.Orchestrator
	router   http.Handler
	master   string // traefik.yml of the master, as the server writes it
	mu       sync.Mutex
	worker   map[string]string // the worker's Traefik files
	actions  []string          // node: action, in order
	refuse   map[string]string // action -> the error an agent answers with
	onReload func(string)
}

func newAccessLogRig(t *testing.T) *accessLogRig {
	t.Helper()
	database, err := store.OpenDB(filepath.Join(t.TempDir(), "tako.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := storetest.Migrate(database); err != nil {
		t.Fatal(err)
	}
	previous := consoleTraefikDir
	consoleTraefikDir = t.TempDir()
	t.Cleanup(func() { consoleTraefikDir = previous })

	rig := &accessLogRig{t: t, worker: map[string]string{"traefik.yml": installedTraefikYML}, refuse: map[string]string{}}
	rig.master = filepath.Join(consoleTraefikDir, "traefik.yml")
	if err := os.WriteFile(rig.master, []byte(installedTraefikYML), 0o644); err != nil {
		t.Fatal(err)
	}
	rig.orch = orchestrator.New(database, events.NewBus(), "test-secret")
	rig.router = newTestRouter(t, database, rig.orch)
	ctx := context.Background()
	if err := rig.orch.EnsureMasterNode(ctx, "10.0.0.1", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := testutil.RegisterNode(rig.orch, ctx, &takov1.RegisterNodeRequest{NodeId: "node-worker", Name: "worker", Role: "worker"}); err != nil {
		t.Fatal(err)
	}
	rig.connect(rig.orch.MasterNodeID())
	rig.connect("node-worker")
	return rig
}

func (rig *accessLogRig) connect(nodeID string) {
	files := workerTraefikAgent(rig.worker)
	tasks := make(chan *takov1.MasterTask, 4)
	sess := rig.orch.RegisterAgentSession(nodeID, tasks)
	done := make(chan struct{})
	rig.t.Cleanup(func() { rig.orch.UnregisterAgentSession(nodeID); close(done) })
	go func() {
		for {
			select {
			case <-done:
				return
			case task := <-tasks:
				action := task.GetContainerAction().GetAction()
				rig.mu.Lock()
				rig.actions = append(rig.actions, nodeID+": "+strings.SplitN(action, ":", 2)[0])
				reason, refused := rig.refuse[action]
				var ok bool
				var msg string
				switch {
				case refused:
					msg = reason
				case action == "reload-traefik":
					ok, msg = true, "Traefik restarted"
				case nodeID == "node-worker":
					ok, msg = files(action)
				default:
					msg = "unsupported action: " + action
				}
				rig.mu.Unlock()
				if action == "reload-traefik" && rig.onReload != nil {
					rig.onReload(nodeID)
				}
				sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.GetTaskId(), Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Success: ok, Message: msg},
				}})
			}
		}
	}()
}

// #579
func TestAccessLogRestartReportsTransitionUntilAgentAnswers(t *testing.T) {
	for _, tt := range []struct {
		name   string
		refuse bool
		want   string
	}{
		{"recovers", false, "active"},
		{"failed restart remains down", true, "degraded"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rig := newAccessLogRig(t)
			nodeStatus := func(id string) string {
				w := rig.do(http.MethodGet, "/api/v1/nodes/"+id, "")
				var got NodeResponse
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
					t.Errorf("GET node %s: %d %s (%v)", id, w.Code, w.Body, err)
				}
				return got.IngressStatus
			}
			if tt.refuse {
				rig.refuse["reload-traefik"] = "Traefik did not start"
			}
			rig.onReload = func(id string) {
				_, err := rig.orch.DB().Exec("UPDATE nodes SET ingress_status = 'degraded' WHERE id = ?", id)
				if err != nil {
					t.Error(err)
				}
				if got := nodeStatus(id); got != "restarting" {
					t.Errorf("node %s during restart = %q, want restarting", id, got)
				}
			}
			decodeAccessLog(t, rig.do(http.MethodPut, "/api/v1/traefik/access-log", `{"enabled":false}`))
			for _, id := range []string{rig.orch.MasterNodeID(), "node-worker"} {
				if got := nodeStatus(id); got != tt.want {
					t.Errorf("node %s after restart = %q, want %q", id, got, tt.want)
				}
			}
		})
	}
}

func (rig *accessLogRig) do(method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	w := httptest.NewRecorder()
	rig.router.ServeHTTP(w, req)
	return w
}

func (rig *accessLogRig) files() (master, worker string) {
	raw, err := os.ReadFile(rig.master)
	if err != nil {
		rig.t.Fatal(err)
	}
	rig.mu.Lock()
	defer rig.mu.Unlock()
	return string(raw), rig.worker["traefik.yml"]
}

func (rig *accessLogRig) takeActions() []string {
	rig.mu.Lock()
	defer rig.mu.Unlock()
	taken := rig.actions
	rig.actions = nil
	return taken
}

type accessLogAnswer struct {
	Enabled bool `json:"enabled"`
	Nodes   []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Result string `json:"result"`
		Error  string `json:"error"`
	} `json:"nodes"`
}

func decodeAccessLog(t *testing.T, w *httptest.ResponseRecorder) accessLogAnswer {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var got accessLogAnswer
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestTurningTheAccessLogOffReachesEveryNode(t *testing.T) {
	rig := newAccessLogRig(t)
	if got := decodeAccessLog(t, rig.do(http.MethodGet, "/api/v1/traefik/access-log", "")); !got.Enabled {
		t.Fatal("a cluster that never chose has the access log off")
	}

	got := decodeAccessLog(t, rig.do(http.MethodPut, "/api/v1/traefik/access-log", `{"enabled":false}`))
	if got.Enabled || len(got.Nodes) != 2 {
		t.Fatalf("answer = %+v", got)
	}
	for _, n := range got.Nodes {
		if n.Result != "changed" || n.Error != "" {
			t.Fatalf("node %s: %+v", n.ID, n)
		}
	}
	master, worker := rig.files()
	for name, content := range map[string]string{"master": master, "worker": worker} {
		if strings.Contains(content, "accessLog") || !strings.Contains(content, "dashboard: false # off") {
			t.Fatalf("traefik.yml of the %s:\n%s", name, content)
		}
	}
	actions := strings.Join(rig.takeActions(), "\n")
	for _, want := range []string{rig.orch.MasterNodeID() + ": reload-traefik", "node-worker: traefik-files", "node-worker: reload-traefik"} {
		if !strings.Contains(actions, want) {
			t.Fatalf("no %q in\n%s", want, actions)
		}
	}
	if got := decodeAccessLog(t, rig.do(http.MethodGet, "/api/v1/traefik/access-log", "")); got.Enabled {
		t.Fatal("the setting was not kept")
	}

	// The same choice again restarts nothing.
	got = decodeAccessLog(t, rig.do(http.MethodPut, "/api/v1/traefik/access-log", `{"enabled":false}`))
	for _, n := range got.Nodes {
		if n.Result != "unchanged" {
			t.Fatalf("node %s: %+v", n.ID, n)
		}
	}
	if actions := strings.Join(rig.takeActions(), "\n"); strings.Contains(actions, "reload-traefik") {
		t.Fatalf("Traefik restarted without a change:\n%s", actions)
	}

	// Back on, a node gets a plain JSON log.
	decodeAccessLog(t, rig.do(http.MethodPut, "/api/v1/traefik/access-log", `{"enabled":true}`))
	if _, worker := rig.files(); !strings.HasSuffix(worker, "\naccessLog:\n  format: json\n") {
		t.Fatalf("traefik.yml of the worker:\n%s", worker)
	}

	logs, err := rig.orch.Queries().ListAuditLogs(context.Background(), dbStore.ListAuditLogsParams{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	var recorded int
	for _, l := range logs {
		if l.Action == "set_traefik_access_log" {
			recorded++
		}
	}
	if recorded != 3 {
		t.Fatalf("%d changes of the access log were recorded, want 3", recorded)
	}
}

func TestAccessLogSettingReportsNodesItCouldNotChange(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.orch.UnregisterAgentSession("node-worker")
	rig.mu.Lock()
	rig.refuse["reload-traefik"] = "Traefik did not keep running after the restart"
	rig.mu.Unlock()

	got := decodeAccessLog(t, rig.do(http.MethodPut, "/api/v1/traefik/access-log", `{"enabled":false}`))
	results := map[string]string{}
	for _, n := range got.Nodes {
		results[n.ID] = n.Result + ": " + n.Error
	}
	if r := results["node-worker"]; !strings.HasPrefix(r, "offline: ") {
		t.Fatalf("the offline worker: %q", r)
	}
	if r := results[rig.orch.MasterNodeID()]; r != "failed: Traefik did not keep running after the restart" {
		t.Fatalf("the master: %q", r)
	}
	if got := decodeAccessLog(t, rig.do(http.MethodGet, "/api/v1/traefik/access-log", "")); got.Enabled {
		t.Fatal("the setting was not kept for the nodes that did not get it yet")
	}
}

func TestAccessLogSettingReachesANodeWhenItConnects(t *testing.T) {
	rig := newAccessLogRig(t)
	ctx := context.Background()

	// Without a choice an update changes nothing on a node.
	syncTraefikAccessLogOnConnect(ctx, rig.orch, "node-worker")
	if actions := rig.takeActions(); len(actions) != 0 {
		t.Fatalf("a cluster that never chose was touched: %v", actions)
	}

	if _, err := storeSetting(ctx, rig.orch.Queries(), traefikAccessLogKey, map[string]any{"enabled": false}); err != nil {
		t.Fatal(err)
	}
	syncTraefikAccessLogOnConnect(ctx, rig.orch, "node-worker")
	if _, worker := rig.files(); strings.Contains(worker, "accessLog") {
		t.Fatalf("traefik.yml of the worker:\n%s", worker)
	}
	if actions := strings.Join(rig.takeActions(), "\n"); !strings.Contains(actions, "node-worker: reload-traefik") {
		t.Fatalf("Traefik of the worker was not restarted:\n%s", actions)
	}
}

func TestReloadTraefik(t *testing.T) {
	rig := newAccessLogRig(t)
	if w := rig.do(http.MethodPost, "/api/v1/nodes/node-worker/traefik/reload", ""); w.Code != http.StatusOK {
		t.Fatalf("reload = %d %s", w.Code, w.Body)
	}
	if actions := rig.takeActions(); len(actions) != 1 || actions[0] != "node-worker: reload-traefik" {
		t.Fatalf("actions = %v", actions)
	}

	rig.mu.Lock()
	rig.refuse["reload-traefik"] = "Traefik did not keep running after the restart, so sites on this node are down"
	rig.mu.Unlock()
	w := rig.do(http.MethodPost, "/api/v1/nodes/node-worker/traefik/reload", "")
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "sites on this node are down") {
		t.Fatalf("a failed reload = %d %s", w.Code, w.Body)
	}

	rig.mu.Lock()
	rig.refuse["reload-traefik"] = "unsupported action: reload-traefik"
	rig.mu.Unlock()
	w = rig.do(http.MethodPost, "/api/v1/nodes/node-worker/traefik/reload", "")
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "too old") {
		t.Fatalf("an old agent = %d %s", w.Code, w.Body)
	}

	if w := rig.do(http.MethodPost, "/api/v1/nodes/nope/traefik/reload", ""); w.Code != http.StatusNotFound {
		t.Fatalf("an unknown node = %d %s", w.Code, w.Body)
	}
}

// The master's own start-up reconcile leaves a log that was turned off alone.
func TestStartupKeepsTheAccessLogOff(t *testing.T) {
	rig := newAccessLogRig(t)
	ctx := context.Background()
	if _, err := storeSetting(ctx, rig.orch.Queries(), traefikAccessLogKey, map[string]any{"enabled": false}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rig.master, []byte("api: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed, err := EnsureTraefikAccessLogConfigAt(ctx, rig.orch, rig.master); err != nil || changed {
		t.Fatalf("changed = %v, err = %v", changed, err)
	}
	if master, _ := rig.files(); master != "api: {}\n" {
		t.Fatalf("traefik.yml of the master:\n%s", master)
	}
}

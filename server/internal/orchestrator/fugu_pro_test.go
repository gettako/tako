package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gettako.dev/tako/internal/pki"
)

// proRig is a master with a Tako Pro that takes 3 events at once and keeps what it is told.
type proRig struct {
	*fuguRig
	mu       sync.Mutex
	down     bool
	wants    bool
	started  int
	token    string
	ticks    []fuguProTick
	cursor   int64
	messages []string
	seen     []string // the IDs of the events
	state    string
}

func newProRig(t *testing.T) *proRig {
	r := &proRig{fuguRig: newFuguRig(t), wants: true}
	ca, err := pki.Load(context.Background(), r.orch.db, []string{"127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	r.orch.SetPKI(ca)
	r.orch.masterNodeID = "a"
	before := r.moveRig.fugu
	r.moveRig.fugu = func(node, action string) (string, bool) {
		raw, ok := strings.CutPrefix(action, "fugu-pro:")
		if !ok {
			return before(node, action)
		}
		var req fuguProRequest
		_ = json.Unmarshal([]byte(raw), &req)
		r.mu.Lock()
		defer r.mu.Unlock()
		if node != "a" {
			t.Errorf("sent to %s", node)
		}
		r.down = req.Remove
		if !req.Remove {
			r.started++
			r.token = req.Token
		}
		return "", true
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if q.Header.Get("Authorization") != "Bearer "+r.token {
			t.Error("asked without the token")
		}
		if q.URL.Path != "/tick" {
			body, _ := io.ReadAll(q.Body)
			if q.Method != "GET" {
				r.state = string(body)
			}
			_, _ = fmt.Fprintf(w, `{"path":%q}`, q.URL.RequestURI())
			return
		}
		var tick fuguProTick
		if err := json.NewDecoder(q.Body).Decode(&tick); err != nil {
			t.Error(err)
		}
		r.ticks = append(r.ticks, tick)
		a := map[string]any{"cursor": -1, "status": map[string]any{"pro": r.wants}, "state": json.RawMessage(`{"licence":"` + r.state + `"}`), "messages": []any{}}
		if r.wants {
			r.cursor = min(r.cursor, tick.LastSeq)
			for i, e := range tick.Events {
				if i < 3 {
					r.seen, r.cursor = append(r.seen, e.ID), e.Seq
				}
			}
			a["cursor"] = r.cursor
		}
		r.messages = slices.DeleteFunc(r.messages, func(id string) bool { return slices.Contains(tick.Told, id) })
		list := []map[string]string{}
		for _, id := range r.messages {
			list = append(list, map[string]string{"id": id, "title": "Title " + id, "body": "b"})
		}
		a["messages"] = list
		_ = json.NewEncoder(w).Encode(a)
	}))
	t.Cleanup(srv.Close)
	r.orch.fuguPro.url = srv.URL
	return r
}

func (r *proRig) install() {
	r.t.Helper()
	if err := r.orch.InstallFuguPro(context.Background()); err != nil {
		r.t.Fatal(err)
	}
	for range 200 {
		if p, _ := r.orch.FuguPro(context.Background()); !p.Applying {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.t.Fatal("it is still being installed")
}

func (r *proRig) event(n int) {
	r.exec(fmt.Sprintf(`INSERT INTO fugu_events (id, service_id, at, action, client_ip, method, host, path, rules)
		VALUES ('e%d', 's', 1000, 'blocked', '192.0.2.1', 'GET', 'web.test', '/', '[{"name":"native_rule:1"}]')`, n))
}

func TestFuguProGetsEachEvent(t *testing.T) {
	r := newProRig(t)
	ctx := context.Background()
	r.orch.tickFuguPro(ctx)
	if len(r.ticks) != 0 || r.started != 0 {
		t.Fatal("it was asked before it was installed")
	}
	r.exec(`INSERT INTO node_fugu (node_id) VALUES ('a'), ('b')`)
	r.exec(`INSERT INTO service_fugu (service_id, settings) VALUES ('s', '{"mode":"block","exclusions":[{"path":"/a","rule":"native_rule:1"}]}')`)
	for n := range 7 {
		r.event(n)
	}
	r.install()
	if want := []string{"e0", "e1", "e2", "e3", "e4", "e5", "e6"}; !slices.Equal(r.seen, want) {
		t.Errorf("events %v", r.seen)
	}
	first := r.ticks[0]
	if first.NodesInUse != 1 || len(first.InstallationID) != 32 || len(first.Services) != 1 || first.Services[0].Project != "p" || len(first.Services[0].Exclusions) != 1 {
		t.Errorf("%+v", first)
	}
	r.event(7)
	r.orch.tickFuguPro(ctx)
	if len(r.seen) != 8 || r.started != 1 {
		t.Errorf("events %v, started %d times", r.seen, r.started)
	}
	p, err := r.orch.FuguPro(ctx)
	if err != nil || !p.Installed || p.Error != "" || p.Status["pro"] != true || p.InstallationID != first.InstallationID {
		t.Errorf("%+v %v", p, err)
	}
}

// Without a licence it takes no events, and they are not sent either.
func TestFuguProWithoutALicenceGetsNoEvents(t *testing.T) {
	r := newProRig(t)
	r.wants = false
	r.event(1)
	r.install()
	r.orch.tickFuguPro(context.Background())
	if n := len(r.ticks); n != 2 || len(r.ticks[1].Events) != 0 {
		t.Errorf("%d ticks, %+v", n, r.ticks[n-1])
	}
	r.wants = true // licensed since
	r.orch.tickFuguPro(context.Background())
	r.orch.tickFuguPro(context.Background())
	if !slices.Equal(r.seen, []string{"e1"}) {
		t.Errorf("events %v", r.seen)
	}
}

func TestFuguProStateSurvives(t *testing.T) {
	r := newProRig(t)
	ctx := context.Background()
	r.install()
	res, err := r.orch.AskFuguPro(ctx, "PUT", "/api/licence?x=1", strings.NewReader("L1"))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if string(body) != `{"path":"/api/licence?x=1"}` {
		t.Errorf("%s", body)
	}
	if got, _ := r.orch.setting(ctx, fuguProStateKey); got != `{"licence":"L1"}` {
		t.Errorf("stored %s", got)
	}
	// Removed and installed again, and restored with another key: the licence is still there.
	if err := r.orch.RemoveFuguPro(ctx, false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.orch.AskFuguPro(ctx, "GET", "/api/status", strings.NewReader("")); err != ErrNoFuguPro {
		t.Errorf("after the removal: %v", err)
	}
	r.exec(`INSERT INTO cluster_settings (key, value) VALUES ('fugu_pro', '{"token":"enc:v1:b2YgYW5vdGhlciBrZXkgYW5kIGxvbmcgZW5vdWdo"}')`)
	r.orch.tickFuguPro(ctx)
	if last := r.ticks[len(r.ticks)-1]; string(last.State) != `{"licence":"L1"}` || len(r.token) < 32 || strings.HasPrefix(r.token, "enc:") {
		t.Errorf("state %s", last.State)
	}
	if err := r.orch.RemoveFuguPro(ctx, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.orch.setting(ctx, fuguProStateKey); got != "" {
		t.Errorf("after the purge %s", got)
	}
}

func TestFuguProIsStartedAgain(t *testing.T) {
	r := newProRig(t)
	ctx := context.Background()
	r.install()
	r.mu.Lock()
	r.down = true
	r.mu.Unlock()
	r.orch.tickFuguPro(ctx)
	if p, _ := r.orch.FuguPro(ctx); !strings.Contains(p.Error, "502") || p.Status["pro"] != true || r.started != 1 {
		t.Errorf("%+v, started %d times", p, r.started)
	}
	r.orch.fuguPro.sent = time.Now().Add(-2 * time.Minute)
	r.orch.tickFuguPro(ctx)
	if p, _ := r.orch.FuguPro(ctx); p.Error != "" || r.started != 2 {
		t.Errorf("%+v, started %d times", p, r.started)
	}
}

func TestFuguProMessagesReachEachChannelOnce(t *testing.T) {
	r := newProRig(t)
	ctx := context.Background()
	got := map[string][]string{}
	refuse := true
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		body, _ := io.ReadAll(q.Body)
		if q.URL.Path == "/slack" && refuse {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		got[q.URL.Path] = append(got[q.URL.Path], string(body))
	}))
	defer hook.Close()
	r.exec(`INSERT INTO cluster_settings (key, value) VALUES ('platform_settings', '{"notificationsEnabled":true,"webhookUrl":"` + hook.URL + `/discord","slackWebhook":"` + hook.URL + `/slack"}')`)
	r.messages = []string{"m1"}
	r.install()
	r.orch.tickFuguPro(ctx)
	if len(got["/discord"]) != 1 || len(got["/slack"]) != 0 || len(r.messages) != 1 {
		t.Fatalf("%v, open %v", got, r.messages)
	}
	refuse = false
	r.exec(`DELETE FROM notification_failures`) // the pause is over
	r.orch.tickFuguPro(ctx)
	r.orch.tickFuguPro(ctx)
	if len(got["/discord"]) != 1 || len(got["/slack"]) != 1 || len(r.messages) != 0 {
		t.Errorf("%v, open %v", got, r.messages)
	}
}

// It runs on, whatever became of the agent or of the notification channels.
func TestFuguProGoesOnWithoutTheAgent(t *testing.T) {
	r := newProRig(t)
	ctx := context.Background()
	r.install()
	r.orch.fuguPro.sent, r.orch.fuguPro.cursor = time.Time{}, 0 // the master started again
	r.orch.masterNodeID = "gone"
	for n := range 7 {
		r.event(n)
	}
	r.exec(`INSERT INTO cluster_settings (key, value) VALUES ('platform_settings', '"nonsense"')`)
	r.messages = []string{"m1"}
	r.orch.tickFuguPro(ctx)
	if p, _ := r.orch.FuguPro(ctx); len(r.seen) != 7 || p.Status["pro"] != true || p.Error == "" || len(r.messages) != 1 {
		t.Errorf("events %v, %+v, messages %v", r.seen, p, r.messages)
	}
}

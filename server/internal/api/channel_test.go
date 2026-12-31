package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/buildinfo"
	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	protoversion "gettako.dev/tako/proto/version"
)

func TestDecideSwitchGate(t *testing.T) {
	running := compat{Schema: 16, Protocol: 1}
	build := func(schema, protocol int) *ChannelTarget {
		return &ChannelTarget{Label: "x", SchemaVersion: schema, ProtocolVersion: protocol}
	}
	cases := []struct {
		name         string
		from, to     string
		target       *ChannelTarget
		err          error
		allowed      bool
		confirm      bool
		reasonHas    string
		targetIsNone bool
	}{
		{name: "nightly to stable, release behind on schema", from: "nightly", to: "stable", target: build(15, 1), reasonHas: "database schema 15, this cluster runs 16"},
		{name: "nightly to stable, release behind on protocol", from: "nightly", to: "stable", target: build(16, 0), reasonHas: "agent protocol 0, this cluster runs 1"},
		{name: "nightly to stable, behind on both", from: "nightly", to: "stable", target: build(10, 0), reasonHas: "schema 10, this cluster runs 16 and agent protocol 0"},
		{name: "nightly to stable, release level with the cluster", from: "nightly", to: "stable", target: build(16, 1), allowed: true},
		{name: "nightly to stable, release ahead", from: "nightly", to: "stable", target: build(18, 2), allowed: true},
		{name: "stable to nightly needs a confirmation", from: "stable", to: "nightly", target: build(16, 1), allowed: true, confirm: true, reasonHas: "way back stays closed"},
		{name: "stable to nightly behind is refused too", from: "stable", to: "nightly", target: build(15, 1), reasonHas: "older program on newer data"},
		{name: "target unreadable is not offered", from: "nightly", to: "stable", err: errors.New("boom"), reasonHas: "cannot be checked", targetIsNone: true},
		{name: "no target is not offered", from: "nightly", to: "stable", reasonHas: "cannot be checked", targetIsNone: true},
	}
	for _, c := range cases {
		got := decideSwitch(c.from, c.to, running, c.target, c.err)
		if got.Allowed != c.allowed || got.RequiresConfirmation != c.confirm || !strings.Contains(got.Reason, c.reasonHas) || (c.targetIsNone && got.Target != nil) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	if got := decideSwitch("stable", "stable", running, nil, nil); !got.Current || got.Allowed {
		t.Errorf("the channel the cluster runs is current, not a move: %+v", got)
	}
}

// githubSource serves what a channel switch reads: the head of main, the release and its
// commit, and for each commit the migrations and protocol version it carries.
type githubSource struct {
	main, release string
	schema        map[string]int // commit -> newest migration
	protocol      map[string]int // commit -> Protocol constant; absent means the file does not exist yet
	hits          atomic.Int32
}

func (g *githubSource) install(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.hits.Add(1)
		ref := r.URL.Query().Get("ref")
		switch p := r.URL.Path; {
		case p == "/repos/gettako/tako/releases":
			_, _ = fmt.Fprintf(w, `[{"tag_name":"v0.4.0","html_url":"https://example.test/r","body":"","prerelease":true}]`)
		case p == "/repos/gettako/tako/commits/v0.4.0":
			_, _ = w.Write([]byte(g.release))
		case strings.HasSuffix(p, "/nightly.yml/runs"):
			w.WriteHeader(404)
		case p == "/repos/gettako/tako/commits/main":
			_, _ = w.Write([]byte(g.main))
		case p == "/repos/gettako/tako/contents/server/internal/store/migrations":
			n, ok := g.schema[ref]
			if !ok {
				http.NotFound(w, r)
				return
			}
			var entries []map[string]string
			for i := 1; i <= n; i++ {
				entries = append(entries, map[string]string{"name": fmt.Sprintf("%05d_m.sql", i)})
			}
			entries = append(entries, map[string]string{"name": "README.md"})
			_ = json.NewEncoder(w).Encode(entries)
		case p == "/repos/gettako/tako/contents/api/proto/version/version.go":
			n, ok := g.protocol[ref]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = fmt.Fprintf(w, "package version\n\nconst Protocol = %d\n", n)
		default:
			http.NotFound(w, r)
		}
	}))
	old := githubAPI
	githubAPI = srv.URL
	compatMu.Lock()
	compatCache = map[string]compat{}
	compatMu.Unlock()
	t.Cleanup(func() { githubAPI = old; srv.Close() })
}

func TestCompatAtReadsSchemaAndProtocolFromACommit(t *testing.T) {
	g := &githubSource{schema: map[string]int{"aaa": 17, "old": 9}, protocol: map[string]int{"aaa": 3}}
	g.install(t)
	ctx := context.Background()
	if c, err := compatAt(ctx, "aaa"); err != nil || c != (compat{Schema: 17, Protocol: 3}) {
		t.Fatalf("got %+v %v", c, err)
	}
	before := g.hits.Load()
	if _, err := compatAt(ctx, "aaa"); err != nil || g.hits.Load() != before {
		t.Fatalf("a commit never changes, so its answer is kept (hits %d -> %d)", before, g.hits.Load())
	}
	if c, err := compatAt(ctx, "old"); err != nil || c != (compat{Schema: 9, Protocol: 1}) {
		t.Fatalf("a commit from before the protocol version existed speaks protocol 1: %+v %v", c, err)
	}
	if _, err := compatAt(ctx, "missing"); err == nil {
		t.Fatal("an unknown commit must be an error, never a guess")
	}
}

// switchRig is a cluster of two workers behind the channel routes, as an admin.
type switchRig struct {
	t      *testing.T
	orch   *orchestrator.Orchestrator
	host   *fakeHost
	coord  *otaCoordinator
	router http.Handler
	github *githubSource
}

func newSwitchRig(t *testing.T, channel string, g *githubSource) *switchRig {
	t.Helper()
	database, err := store.OpenDB(filepath.Join(t.TempDir(), "switch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := storetest.Migrate(database); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(database, events.NewBus(), "test-enroll")
	t.Setenv("TAKO_BACKUP_DIR", t.TempDir())
	oldChannel, oldCommit := buildinfo.Channel, buildinfo.Commit
	t.Cleanup(func() { buildinfo.Channel, buildinfo.Commit = oldChannel, oldCommit })
	buildinfo.Channel, buildinfo.Commit = channel, "runningrunning"
	g.install(t)

	host := &fakeHost{nodes: []otaNodeInfo{
		{ID: "w1", Name: "worker-a", Connected: true, Commit: "runningrunning", Channel: channel},
		{ID: "w2", Name: "worker-b", Connected: true, Commit: "runningrunning", Channel: channel},
	}}
	coord := newOTACoordinator(host, t.TempDir())
	coord.poll = 5 * time.Millisecond
	coord.nodeWindow = 300 * time.Millisecond

	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			role := req.Header.Get("X-Test-Role")
			if role == "" {
				role = "admin"
			}
			next.ServeHTTP(w, req.WithContext(context.WithValue(req.Context(), authUserContextKey, db.User{ID: "u", Role: role})))
		})
	})
	r.Route("/api/v1/system", func(r chi.Router) { registerChannelRoutes(r, orch, coord) })
	return &switchRig{t: t, orch: orch, host: host, coord: coord, router: CheckAnswers(t, r), github: g}
}

func (s *switchRig) post(body string, headers ...string) (int, map[string]any) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/system/channel", bytes.NewBufferString(body))
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	s.router.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (s *switchRig) snapshots() []ClusterBackupSnapshot {
	return listStoredSnapshots(context.Background(), s.orch)
}

func (s *switchRig) waitRun() *OTARun {
	s.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if run := s.coord.Current(); run != nil && run.State != "running" {
			return run
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.t.Fatal("the run did not finish")
	return nil
}

// nodesFollow makes a node do what a real one does once told to switch: report the new build
// and the new channel.
func (s *switchRig) nodesFollow(channel string) {
	s.host.onUpdate = func(h *fakeHost, id string) {
		h.mu.Lock()
		defer h.mu.Unlock()
		target := h.targets[len(h.targets)-1]
		target = strings.TrimPrefix(target, "switch:")
		if _, commit, ok := strings.Cut(target, "@"); ok {
			target = commit
		}
		for i := range h.nodes {
			if h.nodes[i].ID == id {
				h.nodes[i].Commit, h.nodes[i].Channel = target, channel
			}
		}
	}
}

func schemaNow(t *testing.T) int {
	t.Helper()
	n := store.SchemaVersion()
	if n < 16 {
		t.Fatalf("schema version %d", n)
	}
	return n
}

func TestSwitchNightlyToStableRefusedWhenTheReleaseIsBehind(t *testing.T) {
	n := schemaNow(t)
	for name, g := range map[string]*githubSource{
		"schema":   {main: "mainmain", release: "relrel", schema: map[string]int{"relrel": n - 1}, protocol: map[string]int{"relrel": protoversion.Protocol}},
		"protocol": {main: "mainmain", release: "relrel", schema: map[string]int{"relrel": n}, protocol: map[string]int{"relrel": protoversion.Protocol - 1}},
	} {
		s := newSwitchRig(t, "nightly", g)
		code, body := s.post(`{"channel":"stable","confirm":true}`)
		if code != http.StatusConflict || body["code"] != "switch_refused" || !strings.Contains(fmt.Sprint(body["error"]), "older program on newer data") {
			t.Fatalf("%s: %d %v", name, code, body)
		}
		if len(s.snapshots()) != 0 || len(s.host.targets) != 0 || len(s.host.dispatch) != 0 || s.coord.Current() != nil {
			t.Fatalf("%s: a refused switch must touch nothing: snapshots %d dispatch %v", name, len(s.snapshots()), s.host.dispatch)
		}
	}
}

func TestSwitchNightlyToStableTakesALabelledSnapshotThenMovesEveryNode(t *testing.T) {
	n := schemaNow(t)
	g := &githubSource{main: "mainmain", release: "relreleaserel", schema: map[string]int{"relreleaserel": n}, protocol: map[string]int{"relreleaserel": protoversion.Protocol}}
	s := newSwitchRig(t, "nightly", g)
	s.nodesFollow("stable")

	code, body := s.post(`{"channel":"stable"}`)
	if code != http.StatusAccepted {
		t.Fatalf("%d %v", code, body)
	}
	snaps := s.snapshots()
	if len(snaps) != 1 || snaps[0].Label != "before moving from nightly+running to stable" {
		t.Fatalf("one labelled snapshot must exist before the move: %+v", snaps)
	}
	run := s.waitRun()
	if run.State != "succeeded" || run.Channel != "stable" || run.Tag != "v0.4.0" || run.SnapshotID != snaps[0].ID {
		t.Fatalf("run %+v", run)
	}
	for _, target := range s.host.targets {
		if target != "switch:v0.4.0@relreleaserel" {
			t.Fatalf("every node gets the release and is told it is a switch: %v", s.host.targets)
		}
	}
	if len(s.host.targets) != 2 {
		t.Fatalf("both workers move: %v", s.host.targets)
	}
}

func TestSwitchStableToNightlyNeedsConfirmationAndSnapshotsFirst(t *testing.T) {
	n := schemaNow(t)
	g := &githubSource{main: "mainmainmain", release: "rel", schema: map[string]int{"mainmainmain": n + 1}, protocol: map[string]int{"mainmainmain": protoversion.Protocol}}
	s := newSwitchRig(t, "stable", g)
	s.nodesFollow("nightly")

	code, body := s.post(`{"channel":"nightly"}`)
	if code != http.StatusConflict || body["code"] != "confirmation_required" {
		t.Fatalf("without confirmation: %d %v", code, body)
	}
	if len(s.snapshots()) != 0 || len(s.host.dispatch) != 0 {
		t.Fatal("an unconfirmed switch must touch nothing, not even a snapshot")
	}

	code, body = s.post(`{"channel":"nightly","confirm":true}`)
	if code != http.StatusAccepted {
		t.Fatalf("with confirmation: %d %v", code, body)
	}
	run := s.waitRun()
	snaps := s.snapshots()
	if run.State != "succeeded" || run.Channel != "nightly" || len(snaps) != 1 || run.SnapshotID != snaps[0].ID || !strings.Contains(snaps[0].Label, "to nightly") {
		t.Fatalf("run %+v snapshots %+v", run, snaps)
	}
	if s.host.targets[0] != "switch:mainmainmain" {
		t.Fatalf("nightly nodes get the bare commit: %v", s.host.targets)
	}
}

func TestSwitchStopsWhenANodeFailsItsPreflight(t *testing.T) {
	n := schemaNow(t)
	g := &githubSource{main: "mainmainmain", schema: map[string]int{"mainmainmain": n}, protocol: map[string]int{"mainmainmain": protoversion.Protocol}}
	s := newSwitchRig(t, "stable", g)
	s.host.preflight = map[string]string{"w2": "cannot reach the Tako repository"}
	code, body := s.post(`{"channel":"nightly","confirm":true}`)
	if code != http.StatusConflict || body["code"] != "preflight_failed" || !strings.Contains(fmt.Sprint(body["error"]), "cannot reach the Tako repository") {
		t.Fatalf("%d %v", code, body)
	}
	if len(s.snapshots()) != 0 || len(s.host.targets) != 0 {
		t.Fatal("a node that cannot take the channel stops the switch before the snapshot")
	}
	if !strings.Contains(strings.Join(s.host.dispatch, ","), "w1:ota-preflight") {
		t.Fatalf("every node is checked: %v", s.host.dispatch)
	}
}

func TestSwitchIsNotCompleteUntilTheNodeReportsTheNewChannel(t *testing.T) {
	n := schemaNow(t)
	g := &githubSource{main: "mainmainmain", schema: map[string]int{"mainmainmain": n}, protocol: map[string]int{"mainmainmain": protoversion.Protocol}}
	s := newSwitchRig(t, "stable", g)
	// The node moves to the commit but still says stable: it refused the channel.
	s.nodesFollow("stable")
	if code, body := s.post(`{"channel":"nightly","confirm":true}`); code != http.StatusAccepted {
		t.Fatalf("%d %v", code, body)
	}
	run := s.waitRun()
	if run.State == "succeeded" || !strings.Contains(fmt.Sprint(run.Nodes), "did not report") {
		t.Fatalf("a node still on the old channel must fail the run: %+v", run)
	}
}

func TestSwitchRequestValidation(t *testing.T) {
	n := schemaNow(t)
	g := &githubSource{main: "mainmainmain", schema: map[string]int{"mainmainmain": n}, protocol: map[string]int{"mainmainmain": protoversion.Protocol}}
	s := newSwitchRig(t, "stable", g)
	if code, _ := s.post(`{"channel":"stable"}`); code != http.StatusConflict {
		t.Fatalf("the channel it already runs: %d", code)
	}
	if code, _ := s.post(`{"channel":"beta"}`); code != http.StatusBadRequest {
		t.Fatalf("unknown channel: %d", code)
	}
	if code, _ := s.post(`{"channel":"nightly","confirm":true}`, "X-Test-Role", "member"); code != http.StatusForbidden {
		t.Fatalf("only an admin may move the cluster: %d", code)
	}
	if len(s.snapshots()) != 0 {
		t.Fatal("none of these may snapshot")
	}
}

func TestSwitchInfoListsBothDirections(t *testing.T) {
	n := schemaNow(t)
	g := &githubSource{main: "mainmainmain", release: "relrel", schema: map[string]int{"relrel": n - 1, "mainmainmain": n}, protocol: map[string]int{"relrel": 1, "mainmainmain": 1}}
	s := newSwitchRig(t, "nightly", g)
	running, err := runningCompat(context.Background(), s.orch.DB())
	if err != nil || running.Schema != n {
		t.Fatalf("%+v %v", running, err)
	}
	opts := channelOptions(context.Background(), running)
	if len(opts) != 2 || opts[0].Channel != "stable" || opts[0].Allowed || opts[0].Reason == "" || !opts[1].Current {
		t.Fatalf("%+v", opts)
	}
	rec := httptest.NewRecorder()
	s.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/system/channel", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("channel = %d %s", rec.Code, rec.Body)
	}
}

func TestSwitchWaitsForEveryNodeToBeOnline(t *testing.T) {
	n := schemaNow(t)
	g := &githubSource{main: "mainmainmain", schema: map[string]int{"mainmainmain": n}, protocol: map[string]int{"mainmainmain": protoversion.Protocol}}
	s := newSwitchRig(t, "stable", g)
	s.host.nodes[1].Connected = false
	code, body := s.post(`{"channel":"nightly","confirm":true}`)
	if code != http.StatusConflict || body["code"] != "nodes_offline" || !strings.Contains(fmt.Sprint(body["error"]), "worker-b") {
		t.Fatalf("%d %v", code, body)
	}
	if len(s.snapshots()) != 0 || len(s.host.targets) != 0 {
		t.Fatal("a cluster with a node away must not start moving")
	}
}

// #445: the update went on without the snapshot it promises.
func TestAnUpdateStopsWithoutItsSnapshot(t *testing.T) {
	rig := newSwitchRig(t, "nightly", &githubSource{main: "newcommit"})
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(context.WithValue(req.Context(), authUserContextKey, db.User{ID: "u", Role: "admin"})))
		})
	})
	r.Route("/api/v1/system", func(r chi.Router) { registerUpdateRoutes(r, rig.orch, rig.coord) })
	update := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		CheckAnswers(t, r).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/system/ota", strings.NewReader("{}")))
		return rec
	}

	broken := filepath.Join(t.TempDir(), "it's a quote")
	t.Setenv("TAKO_BACKUP_DIR", broken)
	if rec := update(); rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "snapshot_failed") {
		t.Fatalf("update = %d %s", rec.Code, rec.Body)
	}
	if run := rig.coord.Current(); run != nil || len(rig.host.targets) != 0 {
		t.Fatalf("a node was updated: %+v %v", run, rig.host.targets)
	}

	t.Setenv("TAKO_BACKUP_DIR", t.TempDir())
	rig.nodesFollow("nightly")
	if rec := update(); rec.Code != http.StatusAccepted {
		t.Fatalf("update = %d %s", rec.Code, rec.Body)
	}
	if run := rig.waitRun(); run.SnapshotID == "" || len(rig.snapshots()) != 1 {
		t.Fatalf("run %+v, snapshots %v", run, rig.snapshots())
	}
}

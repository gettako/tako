package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gettako.dev/tako/internal/buildinfo"
	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// fuguRig is a moveRig whose agents keep what they were told about Fugu, as the real one does.
type fuguRig struct {
	*moveRig
	mu     sync.Mutex
	nodes  map[string]*fuguRequest // what runs there
	routes map[string]string       // node and slug -> how the route was written
	fail   string
	remove bool // removing works although the rest fails
	sent   int
	hold   chan struct{} // the node answers once it is closed
	held   bool          // a policy waits for hold
}

func newFuguRig(t *testing.T) *fuguRig {
	take := fuguRoutesTake
	fuguRoutesTake = 0
	t.Cleanup(func() { fuguRoutesTake = take })
	r := &fuguRig{moveRig: newMoveRig(t), nodes: map[string]*fuguRequest{}, routes: map[string]string{"a web": "direct"}}
	r.moveRig.fugu = func(node, action string) (string, bool) {
		r.mu.Lock()
		if hold := r.hold; hold != nil && strings.HasPrefix(action, "fugu:") {
			r.held = true
			r.mu.Unlock()
			<-hold
			r.mu.Lock()
		}
		defer r.mu.Unlock()
		if raw, ok := strings.CutPrefix(action, "sync-routes:"); ok {
			var p ServiceRouteSyncPayload
			_ = json.Unmarshal([]byte(raw), &p)
			r.routes[node+" "+p.ServiceName] = r.wanted(node, p.ServiceName)
			return "", true
		}
		var req fuguRequest
		if err := json.Unmarshal([]byte(strings.TrimPrefix(action, "fugu:")), &req); err != nil {
			t.Error(err)
		}
		r.sent++
		if r.fail != "" && !(r.remove && req.Remove) {
			return r.fail, false
		}
		r.nodes[node] = &req
		stale := []string{}
		for key, how := range r.routes {
			if n, slug, _ := strings.Cut(key, " "); n == node && how != r.wanted(node, slug) {
				stale = append(stale, slug)
			}
		}
		if req.Remove && len(stale) == 0 {
			delete(r.nodes, node)
		}
		out, _ := json.Marshal(map[string]any{"stale": stale})
		return string(out), true
	}
	return r
}

func (r *fuguRig) wanted(node, slug string) string {
	if req := r.nodes[node]; req != nil {
		if closed, ok := req.Protection[slug]; ok {
			return fmt.Sprintf("fugu closed=%v", closed)
		}
	}
	return "direct"
}

func (r *fuguRig) route(key string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.routes[key]
}

func (r *fuguRig) policy(node string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.nodes[node] == nil {
		return ""
	}
	return string(r.nodes[node].Policy)
}

// set saves the settings as the console does.
func (r *fuguRig) set(mode string, change func(*FuguSettings)) {
	r.t.Helper()
	s := FuguSettings{Mode: mode, Profile: "standard"}
	if change != nil {
		change(&s)
	}
	if err := s.Check(); err != nil {
		r.t.Fatal(err)
	}
	if err := r.orch.SetFuguSettings(context.Background(), "s", s); err != nil {
		r.t.Fatal(err)
	}
	r.orch.RequestFuguChange("a")
}

func (r *fuguRig) addService(node, slug string) string {
	r.t.Helper()
	if _, err := r.orch.db.Exec(`INSERT INTO services (id, project_id, node_id, name, slug, type, image, status)
		VALUES (?1, 'p', ?2, ?1, ?1, 'image', 'nginx:1', 'healthy')`, slug, node); err != nil {
		r.t.Fatal(err)
	}
	return slug
}

func (r *fuguRig) install(node string) {
	r.t.Helper()
	if err := r.orch.InstallFugu(context.Background(), node); err != nil {
		r.t.Fatal(err)
	}
	r.settle(node)
}

func (r *fuguRig) settle(node string) FuguNode {
	r.t.Helper()
	var n FuguNode
	r.wait("Fugu does not settle", func() bool {
		// Asked first: work that ends after the node was read would leave an old answer.
		idle := r.orch.fuguSync(node).running.Load() == 0
		var err error
		if n, err = r.orch.FuguNode(context.Background(), node); err != nil {
			r.t.Fatal(err)
		}
		return idle
	})
	return n
}

func TestAServiceGoesThroughFuguOnlyWhenAsked(t *testing.T) {
	r := newFuguRig(t)
	r.set("monitor", nil)
	if n := r.settle("a"); n.Installed || r.sent != 0 {
		t.Fatalf("a node without Fugu was sent something: %+v", n)
	}
	r.install("a")
	if n := r.settle("a"); !n.Installed || n.Error != "" || r.route("a web") != "fugu closed=false" {
		t.Fatalf("%+v, route %s", n, r.route("a web"))
	}
	r.set("block", func(s *FuguSettings) {
		s.FailClosed, s.Ban = true, "30m"
		s.Exclusions = []FuguExclusion{{Path: "/notes/*", Rule: "native_rule:942100"}, {Path: "/edit", Rule: "native_rule:941100", Field: "ARGS.text"}}
	})
	r.settle("a")
	want := `{"revision":2,"services":{"web":{"mode":"block","profile":"standard","exclusions":[{"path":"/notes/*","rule":"native_rule:942100"},{"path":"/edit","rule":"native_rule:941100","field":"ARGS.text"}],"ban":"30m","fail_closed":true}}}`
	if got := r.policy("a"); got != want || r.route("a web") != "fugu closed=true" {
		t.Errorf("policy %s, route %s", got, r.route("a web"))
	}
	// Off, the policy still names the service: a route could be a moment behind.
	r.set("off", nil)
	r.settle("a")
	if got := r.policy("a"); !strings.Contains(got, `"web":{"mode":"off"`) || r.route("a web") != "direct" {
		t.Errorf("policy %s, route %s", got, r.route("a web"))
	}
}

func TestFuguFollowsTheBrandingOfThePages(t *testing.T) {
	r := newFuguRig(t)
	r.set("block", nil)
	r.install("a")
	r.settle("a")
	if got := r.policy("a"); strings.Contains(got, "branding") {
		t.Errorf("a Fugu from before the setting refuses it: %s", got)
	}
	ctx := context.Background()
	if _, err := r.orch.queries.SetSetting(ctx, db.SetSettingParams{Key: "platform_settings", Value: `{"placeholderBranding":false}`}); err != nil {
		t.Fatal(err)
	}
	if err := r.orch.SyncAllFugu(ctx); err != nil {
		t.Fatal(err)
	}
	r.wait("the policy keeps the names", func() bool { return strings.Contains(r.policy("a"), `"branding":false`) })
}

func TestTheSamePolicyKeepsItsRevision(t *testing.T) {
	r := newFuguRig(t)
	r.set("monitor", nil)
	r.install("a")
	r.orch.RequestFuguSync("a")
	r.settle("a")
	if got := r.policy("a"); !strings.Contains(got, `"revision":1,`) {
		t.Error(got)
	}
	sent := r.sent
	if err := r.orch.syncFugu(context.Background(), "a", false); err != nil || r.sent != sent {
		t.Errorf("a deploy sent the same policy again: %v", err)
	}
}

func TestSavesWhileTheNodeIsBusyBecomeOne(t *testing.T) {
	r := newFuguRig(t)
	r.install("a")
	r.set("block", nil)
	r.settle("a")

	hold := make(chan struct{})
	r.mu.Lock()
	r.hold, r.sent = hold, 0
	r.mu.Unlock()
	r.set("monitor", nil)
	r.wait("the first change is not sent", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.held })
	for i := range 8 {
		r.set("block", func(s *FuguSettings) { s.Profile = []string{"standard", "strict"}[i%2] })
	}
	if n, err := r.orch.FuguNode(context.Background(), "a"); err != nil || !n.Applying || !n.Queued {
		t.Errorf("while it waits: %+v %v", n, err)
	}
	r.mu.Lock()
	r.hold = nil
	r.mu.Unlock()
	close(hold)
	if n := r.settle("a"); n.Error != "" || n.Applying || n.Queued {
		t.Errorf("at the end: %+v", n)
	}
	if r.sent != 2 || !strings.Contains(r.policy("a"), `"profile":"strict"`) {
		t.Errorf("sent %d times, the last is %s", r.sent, r.policy("a"))
	}

	// Nothing changed, so there is nothing to send. After a failure there is.
	r.set("block", func(s *FuguSettings) { s.Profile = "strict" })
	r.settle("a")
	if r.sent != 2 {
		t.Error("the same settings were sent again")
	}
	r.exec(`UPDATE node_fugu SET error = 'it failed'`)
	r.set("block", func(s *FuguSettings) { s.Profile = "strict" })
	if n := r.settle("a"); r.sent != 3 || n.Error != "" {
		t.Errorf("after a failure: sent %d times, %+v", r.sent, n)
	}
}

func TestRemovingFuguLeadsRoutesPastItFirst(t *testing.T) {
	r := newFuguRig(t)
	r.set("block", nil)
	r.install("a")
	if err := r.orch.RemoveFugu(context.Background(), "a", false); err != nil {
		t.Fatal(err)
	}
	if n := r.settle("a"); n.Installed || r.route("a web") != "direct" || r.policy("a") != "" {
		t.Errorf("%+v, route %s", n, r.route("a web"))
	}
	if s, _, _ := r.orch.FuguSettings(context.Background(), "s"); s.Mode != "block" {
		t.Errorf("the service lost its settings: %+v", s)
	}
}

func TestAPurgeForgetsTheServicesOfThatNodeOnly(t *testing.T) {
	r := newFuguRig(t)
	ctx := context.Background()
	r.set("block", nil)
	r.install("a")
	other := r.addService("b", "api")
	if err := r.orch.SetFuguSettings(ctx, other, FuguSettings{Mode: "monitor", Profile: "standard"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"s", other} {
		if _, err := r.orch.db.Exec(`INSERT INTO fugu_events (id, service_id, at, action, client_ip, method, host, path, rules)
			VALUES (?1, ?1, 1, 'blocked', '', '', '', '', '[]')`, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.orch.RemoveFugu(ctx, "a", true); err != nil {
		t.Fatal(err)
	}
	if n := r.settle("a"); n.Installed || r.route("a web") != "direct" {
		t.Errorf("%+v, route %s", n, r.route("a web"))
	}
	for _, table := range []string{"service_fugu", "fugu_events"} {
		if left := r.str("SELECT group_concat(service_id) FROM " + table); left != other {
			t.Errorf("%s has %q, want only %q", table, left, other)
		}
	}
}

func TestAChangeIsAppliedOnceTraefikUsesIt(t *testing.T) {
	r := newFuguRig(t)
	r.install("a")
	fuguRoutesTake = 300 * time.Millisecond
	r.set("block", nil)
	r.wait("the route is not written", func() bool { return r.route("a web") != "direct" })
	if n, err := r.orch.FuguNode(context.Background(), "a"); err != nil || !n.Applying {
		t.Errorf("done before Traefik had the time to read the route: %+v %v", n, err)
	}
	r.settle("a")
}

func TestTheBansOfAService(t *testing.T) {
	r := newFuguRig(t)
	ctx := context.Background()
	carry := fuguCarryAfter
	t.Cleanup(func() { fuguCarryAfter = carry })
	fuguCarryAfter = 20 * time.Millisecond
	long := func(s *FuguSettings) { s.Ban = "30m" }
	r.install("a")
	r.set("block", long)
	r.settle("a")
	log := func(action, ip string, at time.Time) {
		t.Helper()
		line := fmt.Sprintf(`{"id":%q,"ts":%q,"action":%q,"service":"web","client_ip":%q}`, action+ip, at.Format(time.RFC3339Nano), action, ip)
		if _, err := r.orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "a", FuguStatus: "running", FuguLog: [][]byte{[]byte(line)}}); err != nil {
			t.Fatal(err)
		}
	}
	list := func() []FuguBanned {
		t.Helper()
		bans, err := r.orch.ServiceFuguBans(ctx, "a", "s")
		if err != nil {
			t.Fatal(err)
		}
		return bans
	}
	check := func(when string, want ...string) {
		t.Helper()
		got := []string{}
		for _, b := range list() {
			got = append(got, b.Address)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", when, got, want)
		}
	}
	// What Fugu is told, as "address" and "-id" of a lifted one.
	sent := func(when string, want ...string) {
		t.Helper()
		got := []string{}
		if !waitFor(func() bool {
			var p fuguPolicy
			if err := json.Unmarshal([]byte(r.policy("a")), &p); err != nil {
				t.Fatal(err)
			}
			got = got[:0]
			for _, b := range p.Services["web"].Bans {
				got = append(got, b.Address)
			}
			for _, id := range p.Services["web"].Lifted {
				got = append(got, "-"+id)
			}
			return slices.Equal(got, want)
		}) {
			t.Errorf("%s: Fugu knows %v, want %v", when, got, want)
		}
		r.settle("a")
	}
	r.exec(`UPDATE service_fugu SET bans_from = 1`)
	now := time.Now().UTC().Truncate(time.Millisecond)
	log("banned", "203.0.113.1", now.Add(-31*time.Minute))
	check("one that is over")
	log("banned", "203.0.113.7", now.Add(-20*time.Minute))
	log("banned", "2001:db8::5", now.Add(-10*time.Minute))
	log("banned", "2001:db8::5", now.Add(-10*time.Minute)) // a line may come twice
	log("blocked", "203.0.113.9", now)
	check("two that last", "2001:db8::/64", "203.0.113.7")
	if bans := list(); len(bans) != 2 || !bans[1].Until.Equal(now.Add(10*time.Minute)) || !bans[1].Since.Equal(now.Add(-20*time.Minute)) || bans[1].Manual {
		t.Errorf("they begin or end at another time: %v", bans)
	}
	sent("both", "2001:db8::", "203.0.113.7")

	r.set("block", func(s *FuguSettings) { long(s); s.Profile = "strict" })
	check("after another change", "2001:db8::/64", "203.0.113.7")
	letIn := func(address string) string {
		t.Helper()
		id, _, err := r.orch.SaveFuguRule(ctx, fuguTestRule("x", "allow", fuguIP("in", false, address)), "")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	id := letIn("203.0.113.7")
	check("a rule lets one address in", "2001:db8::/64")
	if _, err := r.orch.RemoveFuguRule(ctx, id); err != nil {
		t.Fatal(err)
	}

	// By hand.
	ban := func(text string, length time.Duration) error {
		_, err := r.orch.BanFuguAddress(ctx, "a", "s", netip.MustParseAddr(text), length)
		return err
	}
	if err := ban("::ffff:198.51.100.1", time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := ban("2001:db8::9", 2*time.Hour); err != nil { // longer than the one that goes on
		t.Fatal(err)
	}
	r.orch.RequestFuguChange("a")
	check("by hand", "2001:db8::/64", "198.51.100.1", "203.0.113.7")
	bans := list()
	if !bans[0].Manual || !bans[1].Manual || bans[2].Manual {
		t.Errorf("who banned them: %+v", bans)
	}
	sent("all", "2001:db8::", "198.51.100.1", "2001:db8::", "203.0.113.7")
	for _, length := range []time.Duration{0, FuguMaxBan + time.Minute} {
		if ban("198.51.100.2", length) == nil {
			t.Errorf("banned for %v", length)
		}
	}
	t.Setenv("TAKO_FUGU_TRUSTED_PROXIES", "198.51.100.0/24")
	if ban("198.51.100.2", time.Hour) == nil {
		t.Error("banned a proxy")
	}
	t.Setenv("TAKO_FUGU_TRUSTED_PROXIES", "")

	// Lifting one ends all of its address, and names the one Fugu began.
	if ok, err := r.orch.LiftFuguBan(ctx, "s", bans[0].ID); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := r.orch.LiftFuguBan(ctx, "s", bans[0].ID); ok || err != nil {
		t.Error("lifted twice", err)
	}
	if ok, _ := r.orch.LiftFuguBan(ctx, "other", bans[1].ID); ok {
		t.Error("lifted through another service")
	}
	r.orch.RequestFuguChange("a")
	check("after lifting", "198.51.100.1", "203.0.113.7")
	sent("after lifting", "198.51.100.1", "203.0.113.7", "-"+bans[0].ID, "-banned2001:db8::5")

	r.set("block", func(s *FuguSettings) { s.Ban = "1h" })
	check("another length leaves those by hand", "198.51.100.1")
	log("banned", "203.0.113.8", now.Add(-time.Minute))
	check("a line from before the change", "198.51.100.1")
	r.set("monitor", long)
	check("in monitor mode")
	if ban("198.51.100.2", time.Hour) == nil {
		t.Error("banned in monitor mode")
	}
	r.settle("a")
	if p := r.policy("a"); strings.Contains(p, "bans") || strings.Contains(p, "lifted") {
		t.Errorf("an older Fugu refuses %s", p)
	}
	r.set("block", nil)
	letIn("198.51.100.2")
	check("in block mode again", "198.51.100.1")
	if ban("198.51.100.2", time.Hour) == nil {
		t.Error("banned an address that a rule lets in")
	}

	r.settle("a")
	if err := r.orch.RemoveFugu(ctx, "a", false); err != nil {
		t.Fatal(err)
	}
	check("without Fugu")
	if ban("198.51.100.3", time.Hour) == nil {
		t.Error("banned without Fugu")
	}
	r.install("a")
	check("installed again")
}

func waitFor(ok func() bool) bool {
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return true
		}
	}
	return ok()
}

func TestFuguUsageIsNotThatOfAService(t *testing.T) {
	r := newFuguRig(t)
	r.install("a")
	beat := func(names ...string) {
		t.Helper()
		req := &takov1.HeartbeatRequest{NodeId: "a", FuguStatus: "running"}
		for _, name := range names {
			req.Containers = append(req.Containers, &takov1.ContainerTelemetry{Name: name, CpuPercent: 1.5, MemoryUsedMb: 105, State: "running"})
		}
		if _, err := r.orch.Heartbeat(context.Background(), req); err != nil {
			t.Fatal(err)
		}
	}
	beat("tako-app-web-abc1234-r0", "tako-fugu", "tako-fugu-next", "tako-fugu-crowdsec")
	n := r.settle("a")
	if u := n.Usage["crowdsec"]; len(n.Usage) != 2 || u.CPUPercent != 1.5 || u.MemoryUsedMB != 105 {
		t.Errorf("usage %+v", n.Usage)
	}
	r.orch.telemetry.mu.RLock()
	defer r.orch.telemetry.mu.RUnlock()
	_, proxy := r.orch.telemetry.latest["tako-fugu"]
	_, next := r.orch.telemetry.latest["tako-fugu-next"]
	if proxy || next || len(r.orch.telemetry.latest) == 0 {
		t.Errorf("the telemetry of the services: %v", r.orch.telemetry.latest)
	}
}

func TestFuguState(t *testing.T) {
	r := newFuguRig(t)
	ctx := context.Background()
	check := func(want string) {
		t.Helper()
		if got := r.orch.FuguState(ctx, "a"); got != want {
			t.Errorf("state %q, want %q", got, want)
		}
	}
	check("")
	r.install("a")
	r.settle("a")
	check("running")
	for change, want := range map[string]string{
		"error = 'x'":                        "degraded",
		"status = 'fugu is not running'":     "down",
		"status = 'crowdsec is not running'": "engine_down",
		"engine_down = 'standard'":           "engine_down",
		"error = 'x', engine_down = 'x'":     "engine_down",
	} {
		r.exec("UPDATE node_fugu SET error = '', status = 'running', engine_down = ''")
		check("running")
		r.exec("UPDATE node_fugu SET " + change)
		check(want)
	}
	r.exec("UPDATE node_fugu SET error = ?, status = '', engine_down = ''", fuguPending)
	r.orch.fuguSync("a").running.Add(1)
	check("applying")
	r.orch.fuguSync("a").running.Add(-1)
	check("degraded") // the server stopped in the middle
	r.orch.UnregisterAgentSession("a")
	check("unknown")
}

// #532: CrowdSec was created again and again, and the node kept showing Fugu as running.
func TestAnOutageOfTheEngineShowsForAWhile(t *testing.T) {
	r := newFuguRig(t)
	r.install("a")
	now := time.Now().Add(time.Second) // after the change that installed it
	line := func(action string, at time.Time) []byte {
		return fmt.Appendf(nil, `{"ts":"%s","action":"%s","detail":"standard"}`, at.UTC().Format(time.RFC3339Nano), action)
	}
	beat := func(status string, lines ...[]byte) FuguNode {
		t.Helper()
		if _, err := r.orch.Heartbeat(context.Background(), &takov1.HeartbeatRequest{NodeId: "a", FuguStatus: status, FuguLog: lines}); err != nil {
			t.Fatal(err)
		}
		return r.settle("a")
	}

	if n := beat("running", line("engine_up", now)); n.Health != "running" {
		t.Errorf("an end without an outage: %+v", n)
	}
	n := beat("running", line("engine_down", now), line("engine_up", now))
	if n.Health != "degraded" || n.HealthSince == nil || n.Error != "" {
		t.Errorf("an outage between two heartbeats: %+v", n)
	}
	since := *n.HealthSince
	r.exec("UPDATE node_fugu SET health_since = health_since - 60000")
	if n = beat("running"); n.HealthSince == nil || !n.HealthSince.Equal(since.Add(-time.Minute)) {
		t.Errorf("the start moved: %+v", n)
	}
	r.exec("UPDATE node_fugu SET engine_up_at = ?", time.Now().Add(-fuguOutageShows).UnixMilli())
	if n = beat("running"); n.Health != "running" {
		t.Errorf("it never ends: %+v", n)
	}
	if n = beat("running", line("engine_down", now)); n.Health != "engine_down" || n.HealthSince == nil || time.Since(*n.HealthSince) > time.Minute {
		t.Errorf("an outage: %+v", n)
	}

	// Without visitors Fugu asks nothing, so only the container tells.
	r.exec("UPDATE node_fugu SET engine_down = '', health = 'running', engine_up_at = 0")
	if n = beat("crowdsec is not running"); n.Health != "engine_down" {
		t.Errorf("a stopped engine: %+v", n)
	}
	if n = beat("running"); n.Health != "degraded" || n.HealthSince == nil {
		t.Errorf("a stopped engine that came back: %+v", n)
	}
}

func TestAFailureShowsAndIsTriedAgain(t *testing.T) {
	r := newFuguRig(t)
	r.fail = "Fugu: the policy was refused"
	r.set("block", nil)
	r.install("a")
	if n := r.settle("a"); n.Error != r.fail {
		t.Fatalf("%+v", n)
	}
	beat := func() {
		t.Helper()
		if _, err := r.orch.Heartbeat(context.Background(), &takov1.HeartbeatRequest{NodeId: "a", FuguStatus: "running"}); err != nil {
			t.Fatal(err)
		}
		r.settle("a")
	}
	r.mu.Lock()
	r.fail = ""
	r.mu.Unlock()
	beat()
	if n := r.settle("a"); n.Error == "" {
		t.Fatal("it did not wait")
	}
	old := fuguRepairAfter
	fuguRepairAfter = 0
	t.Cleanup(func() { fuguRepairAfter = old })
	beat()
	if n := r.settle("a"); n.Error != "" || r.route("a web") != "fugu closed=false" {
		t.Errorf("%+v", n)
	}
	r.exec(`UPDATE node_fugu SET status = 'fugu is not running'`) // reported while it was starting
	r.orch.RequestFuguSync("a")
	if n := r.settle("a"); n.Error != "" {
		t.Errorf("an old report outlives the change: %+v", n)
	}
	beat()
	sent := r.sent
	beat()
	if r.sent != sent {
		t.Error("a healthy node is sent the policy with each heartbeat")
	}
}

func TestTheChannelDecidesWhichFuguAndTakoPro(t *testing.T) {
	was := buildinfo.Channel
	t.Cleanup(func() { buildinfo.Channel = was })
	for _, c := range []struct{ channel, env, fugu, pro string }{
		{"stable", "", defaultFuguImage, defaultTakoProImage},
		{"nightly", "", "ghcr.io/gettako/fugu:nightly", "ghcr.io/gettako/tako-pro:nightly"},
		{"dev", "", "ghcr.io/gettako/fugu:nightly", "ghcr.io/gettako/tako-pro:nightly"},
		{"nightly", "mine:1", "mine:1", "mine:1"},
	} {
		buildinfo.Channel = c.channel
		t.Setenv("TAKO_FUGU_IMAGE", c.env)
		t.Setenv("TAKO_PRO_IMAGE", c.env)
		if fugu, pro := newFuguRequest().Image, takoProImage(); fugu != c.fugu || pro != c.pro {
			t.Errorf("%+v: %s and %s", c, fugu, pro)
		}
	}
}

func TestAFailedInstallationIsTakenBack(t *testing.T) {
	r := newFuguRig(t)
	r.set("block", nil)
	r.fail, r.remove = "Fugu: could not download it", true
	r.install("a")
	if n := r.settle("a"); n.Installed || n.Error != "Fugu was not installed: "+r.fail || r.policy("a") != "" || r.route("a web") != "direct" {
		t.Fatalf("%+v, route %s", n, r.route("a web"))
	}
	if s, _, _ := r.orch.FuguSettings(context.Background(), "s"); s.Mode != "block" {
		t.Errorf("the service lost its settings: %+v", s)
	}
	r.fail = ""
	r.install("a")
	if n := r.settle("a"); !n.Installed || n.Error != "" || r.route("a web") != "fugu closed=false" {
		t.Fatalf("%+v, route %s", n, r.route("a web"))
	}
	// What worked once stays, also when it is asked to install again.
	r.fail = "CrowdSec: it stops right after the start"
	r.install("a")
	if n := r.settle("a"); !n.Installed || n.Error != r.fail {
		t.Errorf("%+v", n)
	}
	r.fail = ""
	if err := r.orch.RemoveFugu(context.Background(), "a", false); err != nil {
		t.Fatal(err)
	}
	if n := r.settle("a"); n.Installed || n.Error != "" {
		t.Errorf("an old failure shows after uninstalling: %+v", n)
	}
}

func TestAMoveMeetsItsPolicyOnTheOtherNode(t *testing.T) {
	r := newFuguRig(t)
	r.set("block", nil)
	r.install("a")
	r.install("b")
	if strings.Contains(r.policy("b"), "web") {
		t.Fatal(r.policy("b"))
	}
	atDeploy := ""
	r.deploy = func(id string) []*takov1.DeployLogChunk { atDeploy = r.policy("b"); return live(id) }
	r.move()
	r.wait("no move", func() bool { return r.service() == "b healthy" })
	if !strings.Contains(atDeploy, `"web":{"mode":"block"`) {
		t.Errorf("the deploy began with %s", atDeploy)
	}
}

func TestOnlyFailClosedNeedsFuguOnTheOtherNode(t *testing.T) {
	r := newFuguRig(t)
	r.install("a")
	r.set("block", func(s *FuguSettings) { s.FailClosed = true })
	r.settle("a")
	if _, err := r.try("b"); err == nil || !strings.Contains(err.Error(), "without Fugu") {
		t.Errorf("a service that fails closed moves: %v", err)
	}
	r.set("block", nil)
	r.deploy = live
	r.move()
	r.wait("no move", func() bool { return r.service() == "b healthy" })
}

func TestAFailClosedServiceIsNotDeployedPastABrokenFugu(t *testing.T) {
	r := newFuguRig(t)
	r.deploy = live
	r.set("block", func(s *FuguSettings) { s.FailClosed = true })
	deploy := func() string {
		t.Helper()
		dep, err := r.orch.TriggerDeploy(context.Background(), "s")
		if err != nil {
			t.Fatal(err)
		}
		r.wait("the deploy does not end", func() bool { return slices.Contains([]string{"live", "failed"}, r.deployment(dep.ID)) })
		return r.deployment(dep.ID)
	}
	if got := deploy(); got != "failed" {
		t.Errorf("without Fugu it is %s", got)
	}
	r.fail = "CrowdSec: it stops right after the start"
	r.install("a")
	if got := deploy(); got != "failed" {
		t.Errorf("with a broken Fugu it is %s", got)
	}
	r.set("block", nil)
	r.settle("a")
	if got := deploy(); got != "live" {
		t.Errorf("failing open it is %s", got)
	}
}

func TestFuguEvents(t *testing.T) {
	r := newFuguRig(t)
	ctx := context.Background()
	r.install("a")
	now := time.Now().UTC().Truncate(time.Millisecond)
	line := func(id, action, service string) []byte {
		return fmt.Appendf(nil, `{"id":"%s","ts":"%s","action":"%s","service":"%s","policy_revision":1,"client_ip":"192.0.2.1","method":"GET","host":"web.test","path":"/.env","query":"id=1%%27--","user_agent":"sqlmap/1.9","status":403,"rules":[{"name":"crowdsecurity/vpatch-env-access","variables":["REQUEST_FILENAME"]}]}`,
			id, now.Format(time.RFC3339Nano), action, service)
	}
	down := func(at time.Time) []byte {
		return fmt.Appendf(nil, `{"ts":"%s","action":"engine_down","detail":"standard"}`, at.Format(time.RFC3339Nano))
	}
	beat := func(node string, lines ...[]byte) {
		t.Helper()
		if _, err := r.orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: node, FuguStatus: "running", FuguLog: lines}); err != nil {
			t.Fatal(err)
		}
	}
	beat("a", []byte("no json"), line("1", "blocked", "web"), line("2", "would_block", "web"), line("3", "blocked", "gone"),
		down(now.Add(time.Minute)))
	beat("a", line("2", "would_block", "web")) // sent again
	beat("b", line("4", "blocked", "web"))     // another service, with the same name on another node
	r.addService("b", "api")
	beat("b", line("5", "body_too_large_blocked", "api"))
	got, err := r.orch.FuguEvents(ctx, FuguFilter{ServiceID: "s"}, 50)
	if err != nil || len(got) != 2 || got[0].ID != "2" || got[1].Rules[0].Name != "crowdsecurity/vpatch-env-access" || got[1].Query != "id=1%27--" || got[1].UserAgent != "sqlmap/1.9" || !got[1].At.Equal(now) {
		t.Fatalf("%+v %v", got, err)
	}
	if older, _ := r.orch.FuguEvents(ctx, FuguFilter{ServiceID: "s", Before: got[0].Seq}, 50); len(older) != 1 || older[0].ID != "1" {
		t.Errorf("the next page is %+v", older)
	}
	for f, want := range map[FuguFilter]string{
		{}:                                    "5 2 1",
		{Result: "blocked"}:                   "5 1",
		{Result: "passed"}:                    "2",
		{Result: "banned"}:                    "",
		{Search: "VPATCH-env"}:                "5 2 1",
		{Search: "web.test/.env"}:             "5 2 1",
		{Search: "/.env?ID=1%27"}:             "5 2 1",
		{Search: "192.0.2.9"}:                 "",
		{Search: "SQLmap"}:                    "5 2 1",
		{Search: "%2"}:                        "5 2 1",
		{Search: "%3"}:                        "",
		{Search: "192.0.2.1", ServiceID: "s"}: "2 1",
	} {
		list, err := r.orch.FuguEvents(ctx, f, 50)
		var ids []string
		for _, e := range list {
			ids = append(ids, e.ID)
		}
		if got := strings.Join(ids, " "); err != nil || got != want {
			t.Errorf("%+v finds %q, want %q (%v)", f, got, want, err)
		}
	}
	if all, _ := r.orch.FuguEvents(ctx, FuguFilter{}, 50); all[0].ServiceID == "s" || all[1].ServiceID != "s" || all[1].ServiceName == "" || all[1].ProjectID == "" {
		t.Errorf("whose events: %+v", all)
	}
	if n := r.settle("a"); !strings.Contains(n.Error, "CrowdSec") {
		t.Errorf("an engine that is down does not show: %+v", n)
	}
	beat("a", []byte(`{"ts":"2026-01-01T00:00:00Z","action":"engine_up"}`))
	if n := r.settle("a"); n.Error != "" {
		t.Errorf("%+v", n)
	}
	beat("a", down(now.Add(time.Minute)))
	r.orch.RequestFuguSync("a")
	r.settle("a")
	beat("a", down(now.Add(-time.Minute))) // from while the engine was replaced
	if n := r.settle("a"); n.Error != "" {
		t.Errorf("the outage outlives a change that worked: %+v", n)
	}
	cleaner := NewRetentionCleaner(r.orch.db, nil, nil)
	if err := cleaner.pruneFugu(ctx, now.AddDate(0, 0, 13)); err != nil || r.str("SELECT COUNT(*) FROM fugu_events") != "3" {
		t.Errorf("after 13 days they are gone: %v", err)
	}
	if err := cleaner.pruneFugu(ctx, now.AddDate(0, 0, 15)); err != nil || r.str("SELECT COUNT(*) FROM fugu_events") != "0" {
		t.Errorf("after 15 days they are still there: %v", err)
	}
}

func TestFuguGroups(t *testing.T) {
	r := newFuguRig(t)
	ctx := context.Background()
	r.install("a")
	start := time.Now().UTC().Truncate(time.Hour).Add(-5 * time.Hour)
	n := 0
	hit := func(after time.Duration, action, ip, path string, rules ...string) {
		t.Helper()
		n++
		matches := []FuguMatch{}
		for _, name := range rules {
			matches = append(matches, FuguMatch{Name: name, Variables: []string{}})
		}
		raw, _ := json.Marshal(matches)
		line := fmt.Appendf(nil, `{"id":"%d","ts":"%s","action":"%s","service":"web","client_ip":"%s","method":"GET","host":"web.test","path":"%s","rules":%s,"engine_ms":%d}`,
			n, start.Add(after).Format(time.RFC3339Nano), action, ip, path, raw, n)
		for range 2 { // each comes twice
			if _, err := r.orch.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "a", FuguStatus: "running", FuguLog: [][]byte{line}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	const v = "192.0.2.1"
	hit(0, "blocked", v, "/a", "native_rule:942100")
	hit(20*time.Minute, "blocked", v, "/b", "native_rule:949110", "native_rule:942190", "native_rule:932100") // the same kind
	hit(21*time.Minute, "blocked", v, "/b", "native_rule:941100")                                             // another kind
	hit(22*time.Minute, "blocked", "192.0.2.2", "/b", "native_rule:942100")                                   // another visitor
	hit(23*time.Minute, "would_block", v, "/b", "native_rule:942100")                                         // another result
	hit(45*time.Minute, "blocked", v, "/c", "native_rule:942100")                                             // less than 30 minutes after the last
	hit(76*time.Minute, "blocked", v, "/d", "native_rule:942100")                                             // more
	hit(77*time.Minute, "engine_unavailable", v, "/e")

	show := func(f FuguFilter, limit int) string {
		t.Helper()
		list, err := r.orch.FuguEvents(ctx, f, limit)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range list {
			text := e.ID
			if f.Grouped {
				text += fmt.Sprintf("x%d+%s", e.Count, e.At.Sub(*e.Since))
			}
			out = append(out, text)
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		f    FuguFilter
		want string
	}{
		{FuguFilter{Grouped: true}, "8x1+0s 7x1+0s 6x3+45m0s 5x1+0s 4x1+0s 3x1+0s"},
		{FuguFilter{Grouped: true, Search: "/b"}, "5x1+0s 4x1+0s 3x1+0s 2x1+0s"},
		{FuguFilter{Grouped: true, Result: "passed"}, "8x1+0s 5x1+0s"},
		{FuguFilter{Grouped: true, ServiceID: "none"}, ""},
		{FuguFilter{GroupID: "1"}, "6 2 1"},
		{FuguFilter{GroupID: "1", Search: "/b"}, "2"},
	} {
		if got := show(c.f, 50); got != c.want {
			t.Errorf("%+v = %q, want %q", c.f, got, c.want)
		}
	}
	first, err := r.orch.FuguEvents(ctx, FuguFilter{Grouped: true}, 3)
	if err != nil || len(first) != 3 {
		t.Fatalf("%+v %v", first, err)
	}
	if got := show(FuguFilter{Grouped: true, Before: first[2].Seq}, 50); got != "5x1+0s 4x1+0s 3x1+0s" {
		t.Errorf("the next page is %q", got)
	}
	if ms := first[0].EngineMs; ms == nil || *ms != 8 {
		t.Errorf("the check took %v", ms)
	}

	hours, err := r.orch.FuguHours(ctx, FuguFilter{}, start)
	if err != nil || len(hours) != 2 || hours[0] != (FuguHour{At: start, Stopped: 5, Passed: 1}) || hours[1] != (FuguHour{At: start.Add(time.Hour), Stopped: 1, Passed: 1}) {
		t.Errorf("hours = %+v %v", hours, err)
	}
	if hours, _ = r.orch.FuguHours(ctx, FuguFilter{Search: "192.0.2.2"}, start); len(hours) != 1 || hours[0].Stopped != 1 {
		t.Errorf("of one visitor = %+v", hours)
	}
	if hours, _ = r.orch.FuguHours(ctx, FuguFilter{}, start.Add(time.Hour)); len(hours) != 1 {
		t.Errorf("since later = %+v", hours)
	}

	countries := func(f FuguFilter, since time.Time) string {
		t.Helper()
		list, err := r.orch.FuguCountries(ctx, f, since, 2)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(list)
	}
	if got := countries(FuguFilter{}, start); got != "[]" {
		t.Errorf("without a database = %s", got)
	}
	r.orch.SetCountryResolver(func(ip string) string {
		return map[string]string{v: "ID", "192.0.2.2": "SG", "192.0.2.3": "SG", "192.0.2.4": "NL"}[ip]
	})
	hit(78*time.Minute, "blocked", "192.0.2.3", "/f", "native_rule:942100")
	hit(79*time.Minute, "blocked", "192.0.2.4", "/f", "native_rule:942100")
	hit(80*time.Minute, "blocked", "10.0.0.1", "/f", "native_rule:942100") // in no country
	if got := countries(FuguFilter{}, start); got != "[{ID 7 1} {SG 2 2}]" {
		t.Errorf("the top two = %s", got)
	}
	if got := countries(FuguFilter{}, start.Add(78*time.Minute)); got != "[{NL 1 1} {SG 1 1}]" {
		t.Errorf("the top two since later = %s", got)
	}
	if got := show(FuguFilter{Country: "SG"}, 50); got != "9 4" {
		t.Errorf("from Singapore = %q", got)
	}
	if got := show(FuguFilter{Country: "FR"}, 50); got != "" {
		t.Errorf("from France = %q", got)
	}
	if hours, _ = r.orch.FuguHours(ctx, FuguFilter{Country: "SG"}, start); len(hours) != 2 || hours[0].Stopped != 1 || hours[1].Stopped != 1 {
		t.Errorf("the hours of Singapore = %+v", hours)
	}
}

func TestFuguSettingsAreChecked(t *testing.T) {
	good := FuguSettings{Mode: "block", Profile: "strict", Ban: "65535h",
		Exclusions: []FuguExclusion{{Path: "/", Rule: "a/b-c_d.e"}, {Path: "/*", Rule: "native_rule:1"}, {Path: "/a", Rule: "a", Field: "ARGS.json.a_b.0[]"}}}
	if err := good.Check(); err != nil {
		t.Errorf("%+v %v", good, err)
	}
	for name, change := range map[string]func(*FuguSettings){
		"mode":         func(s *FuguSettings) { s.Mode = "" },
		"profile":      func(s *FuguSettings) { s.Profile = "paranoid" },
		"ban 0":        func(s *FuguSettings) { s.Ban = "0h" },
		"ban too long": func(s *FuguSettings) { s.Ban = "65536m" },
		"path":         func(s *FuguSettings) { s.Exclusions = []FuguExclusion{{Path: "notes", Rule: "a"}} },
		"star":         func(s *FuguSettings) { s.Exclusions = []FuguExclusion{{Path: "/a*", Rule: "a"}} },
		"query":        func(s *FuguSettings) { s.Exclusions = []FuguExclusion{{Path: "/a?b", Rule: "a"}} },
		"rule":         func(s *FuguSettings) { s.Exclusions = []FuguExclusion{{Path: "/a", Rule: "a,b"}} },
		"any field":    func(s *FuguSettings) { s.Exclusions = []FuguExclusion{{Path: "/a", Rule: "a", Field: "ARGS"}} },
		"field names":  func(s *FuguSettings) { s.Exclusions = []FuguExclusion{{Path: "/a", Rule: "a", Field: "ARGS_NAMES.a"}} },
		"field":        func(s *FuguSettings) { s.Exclusions = []FuguExclusion{{Path: "/a", Rule: "a", Field: "ARGS.a b"}} },
		"no rule":      func(s *FuguSettings) { s.Exclusions = []FuguExclusion{{Path: "/a", Rule: ""}} },
	} {
		s := FuguSettings{Mode: "block", Profile: "standard"}
		change(&s)
		if s.Check() == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestConsolesHearOfCaughtRequests(t *testing.T) {
	r := newFuguRig(t)
	r.addService("a", "shop")
	sub := r.orch.bus.Subscribe()
	defer r.orch.bus.Unsubscribe(sub)
	for line, want := range map[string]int{
		`{"id":"1","ts":"2026-12-27T00:00:00Z","action":"blocked","service":"shop"}`: 1,
		`{"id":"2","ts":"2026-12-27T00:00:00Z","action":"blocked","service":"gone"}`: 0,
		`{"ts":"2026-12-27T00:00:00Z","action":"engine_up"}`:                         0,
	} {
		if err := r.orch.recordFugu(context.Background(), "a", &takov1.HeartbeatRequest{FuguLog: [][]byte{[]byte(line)}, FuguStatus: "running"}); err != nil {
			t.Fatal(err)
		}
		heard := 0
		for len(sub) > 0 {
			if ev := <-sub; ev.Type == events.EventFuguCaught {
				heard++
			}
		}
		if heard != want {
			t.Errorf("%s: heard %d, want %d", line, heard, want)
		}
	}
}

func TestAFloodedServiceKeepsTheEventsOfOthers(t *testing.T) {
	r := newFuguRig(t)
	r.set("monitor", nil)
	ctx := context.Background()
	r.addService("a", "quiet")
	line := func(service string, n int) []byte {
		return fmt.Appendf(nil, `{"id":"%s-%d","ts":"2026-12-27T00:00:00Z","action":"blocked","service":"%s"}`, service, n, service)
	}
	send := func(lines ...[]byte) {
		t.Helper()
		if err := r.orch.recordFugu(ctx, "a", &takov1.HeartbeatRequest{FuguLog: lines, FuguStatus: "running"}); err != nil {
			t.Fatal(err)
		}
	}
	send(line("quiet", 1))
	var flood [][]byte
	for n := range fuguMaxEventsPerService + 50 {
		flood = append(flood, line("web", n))
	}
	send(flood...)
	count := func(slug string) (n int) {
		_ = r.orch.db.QueryRow("SELECT COUNT(*) FROM fugu_events e JOIN services s ON s.id = e.service_id WHERE s.slug = ?", slug).Scan(&n)
		return n
	}
	if web, quiet := count("web"), count("quiet"); web != fuguMaxEventsPerService || quiet != 1 {
		t.Errorf("%d and %d events are left", web, quiet)
	}
}

func TestTrustedProxiesReachThePolicy(t *testing.T) {
	r := newFuguRig(t)
	t.Setenv("TAKO_FUGU_TRUSTED_PROXIES", "203.0.113.0/24, 192.0.2.7")
	r.install("a")
	if got := r.policy("a"); !strings.Contains(got, `"trusted_proxies":["203.0.113.0/24","192.0.2.7/32"]`) {
		t.Errorf("policy: %s", got)
	}
	if _, err := r.orch.Queries().SetSetting(context.Background(), db.SetSettingParams{Key: CloudflareSettingKey, Value: `{"networks":["198.51.100.0/24","203.0.113.0/24"]}`}); err != nil {
		t.Fatal(err)
	}
	if err := r.orch.syncFugu(context.Background(), "a", false); err != nil {
		t.Fatal(err)
	}
	if got := r.policy("a"); !strings.Contains(got, `"trusted_proxies":["198.51.100.0/24","203.0.113.0/24","192.0.2.7/32"]`) {
		t.Errorf("policy with Cloudflare: %s", got)
	}
	t.Setenv("TAKO_FUGU_TRUSTED_PROXIES", "cdn.example")
	if err := r.orch.syncFugu(context.Background(), "a", true); err == nil {
		t.Error("a name was taken for a network")
	}
}

func TestTheNodeTellsHowOldItsRulesAre(t *testing.T) {
	r := newFuguRig(t)
	r.install("a")
	ctx := context.Background()
	if err := r.orch.recordFugu(ctx, "a", &takov1.HeartbeatRequest{FuguStatus: "running", FuguRulesAt: 1_800_000_000, FuguRulesError: "no network"}); err != nil {
		t.Fatal(err)
	}
	n, err := r.orch.FuguNode(ctx, "a")
	if err != nil || n.Rules.CheckedAt == nil || n.Rules.CheckedAt.Unix() != 1_800_000_000 || n.Rules.Error != "no network" {
		t.Errorf("%+v %v", n.Rules, err)
	}
}

// What a release installs is exactly what was tested, whatever happens to a tag.
func TestAReleaseNamesItsImagesByDigest(t *testing.T) {
	pinned := regexp.MustCompile(`:v?[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?@sha256:[0-9a-f]{64}$`)
	for _, image := range []string{defaultFuguImage, defaultFuguEngineImage, defaultTakoProImage} {
		if !pinned.MatchString(image) {
			t.Errorf("%s has no version and digest", image)
		}
	}
}

func TestTheSourcesOfATime(t *testing.T) {
	r := newFuguRig(t)
	at := time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)
	for i, e := range []struct {
		after   time.Duration
		action  string
		address string
	}{
		{-time.Millisecond, "blocked", "192.0.2.1"},
		{0, "blocked", "192.0.2.2"},
		{time.Hour, "would_block", "192.0.2.2"},
		{time.Hour, "banned", "192.0.2.3"},
		{time.Hour, "blocked", "192.0.2.3"},
		{24 * time.Hour, "blocked", "192.0.2.3"},
	} {
		if _, err := r.orch.db.Exec(`INSERT INTO fugu_events (id, service_id, at, action, client_ip, method, host, path, rules)
			VALUES (?, 's', ?, ?, ?, 'GET', 'x', '/', '[]')`, i, at.Add(e.after).UnixMilli(), e.action, e.address); err != nil {
			t.Fatal(err)
		}
	}
	// The limit cuts the list and not the sum.
	got, err := r.orch.FuguSources(context.Background(), "", at, at.Add(24*time.Hour), 1)
	if err != nil || got.Requests != 3 || !slices.Equal(got.Addresses, []FuguSource{{Address: "192.0.2.2", Events: 2}}) {
		t.Errorf("%+v %v", got, err)
	}
}

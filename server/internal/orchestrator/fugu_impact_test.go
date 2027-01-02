package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

type impactRig struct {
	*fuguRig
	sent int
}

// caught has the node report a request.
func (r *impactRig) caught(action, ip, path, rules string, ago time.Duration) {
	r.t.Helper()
	r.sent++
	line := fmt.Appendf(nil, `{"id":"E%d","ts":"%s","action":"%s","service":"web","client_ip":"%s","method":"POST","host":"web.test","path":"%s","query":"q=%d","rules":%s}`,
		r.sent, time.Now().Add(-ago).UTC().Format(time.RFC3339Nano), action, ip, path, r.sent, rules)
	for range 2 { // a line may come twice
		if err := r.orch.recordFugu(context.Background(), "a", &takov1.HeartbeatRequest{FuguLog: [][]byte{line}, FuguStatus: "running"}); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *impactRig) impact() FuguImpact {
	r.t.Helper()
	got, err := r.orch.FuguImpact(context.Background(), "s")
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

// paths is the impact in short.
func (i FuguImpact) paths() (out []string) {
	for _, p := range i.Paths {
		names := []string{}
		for _, r := range p.Rules {
			names = append(names, r.Name+"("+strings.Join(r.Variables, ",")+")")
		}
		out = append(out, strings.TrimSpace(fmt.Sprintf("%s %s %d/%d %s", p.Path, p.Reason, p.Requests, p.Addresses, strings.Join(names, " "))))
	}
	return out
}

const (
	sqlInText = `[{"name":"native_rule:942100","variables":["ARGS.text"]}]`
	sqlInBody = `[{"name":"native_rule:942100","variables":["ARGS.body"]},{"name":"native_rule:941100","variables":["ARGS.body"]}]`
	envFile   = `[{"name":"crowdsecurity/vpatch-env-access","variables":["REQUEST_FILENAME"]}]`
)

// #526
func TestWhatBlockWouldRefuse(t *testing.T) {
	r := &impactRig{fuguRig: newFuguRig(t)}
	r.install("a")
	r.set("monitor", func(s *FuguSettings) { s.Profile = "strict" })
	r.exec(`UPDATE service_fugu SET settings_from = 0`)
	for range 5 {
		r.caught("would_block", "192.0.2.1", "/.env", envFile, time.Hour)
	}
	r.caught("would_block", "192.0.2.2", "/posts/edit", sqlInText, time.Hour)
	r.caught("would_block", "192.0.2.3", "/posts/edit", sqlInBody, time.Minute)
	r.caught("body_too_large", "192.0.2.3", "/import", "[]", time.Hour)
	r.caught("engine_timeout", "192.0.2.3", "/search", "[]", time.Hour)
	// None of these would be refused, or they are too old.
	r.caught("would_ban", "192.0.2.1", "/.env", "[]", time.Hour)
	r.caught("body_truncated", "192.0.2.3", "/upload", "[]", time.Hour)
	r.caught("engine_unavailable", "192.0.2.3", "/", "[]", time.Hour)
	r.caught("would_block", "192.0.2.9", "/old", envFile, 8*24*time.Hour)

	got := r.impact()
	want := []string{
		"/posts/edit rules 2/2 native_rule:941100(ARGS.body) native_rule:942100(ARGS.body,ARGS.text)",
		"/.env rules 5/1 crowdsecurity/vpatch-env-access(REQUEST_FILENAME)",
		"/import too_large 1/1",
		"/search timeout 1/1",
	}
	if got.Of != "block" || got.Requests != 9 || got.Addresses != 3 || got.PathCount != 4 || !reflect.DeepEqual(got.paths(), want) {
		t.Errorf("%+v\n%s", got, strings.Join(got.paths(), "\n"))
	}
	if p := got.Paths[0]; p.Query != "q=7" || p.Method != "POST" {
		t.Errorf("the example is not the newest: %+v", p)
	}

	// A rule that is skipped by now no longer counts. The other one on the page does.
	r.set("monitor", func(s *FuguSettings) {
		s.Profile = "strict"
		s.Exclusions = []FuguExclusion{{Path: "/posts/*", Rule: "native_rule:942100"}, {Path: "/.env", Rule: "crowdsecurity/vpatch-env-access"}}
	})
	if got := r.impact(); got.Requests != 3 || got.paths()[0] != "/import too_large 1/1" || got.paths()[1] != "/posts/edit rules 1/1 native_rule:941100(ARGS.body)" {
		t.Errorf("after skipping: %+v", got.paths())
	}

	// What another detection found says nothing about this one.
	r.set("monitor", nil)
	if got := r.impact(); got.Requests != 0 || got.Since == nil || time.Since(*got.Since) > time.Minute {
		t.Errorf("after a change of the detection: %+v", got)
	}
	r.set("block", func(s *FuguSettings) { s.Profile = "strict" })
	if _, err := r.orch.FuguImpact(context.Background(), "s"); !errors.As(err, new(ErrFuguImpact)) {
		t.Errorf("nothing is stricter than Block with Strict: %v", err)
	}
}

func TestFuguActiveRules(t *testing.T) {
	const rule = "native_rule:942100"
	for name, c := range map[string]struct {
		variables []string
		skipped   FuguExclusion
		left      int
	}{
		"the field":              {[]string{"ARGS.text"}, FuguExclusion{Path: "/a/b", Rule: rule, Field: "ARGS.text"}, 0},
		"one of two fields":      {[]string{"ARGS.text", "ARGS.id"}, FuguExclusion{Path: "/a/b", Rule: rule, Field: "ARGS.text"}, 1},
		"no field":               {[]string{"REQUEST_URI"}, FuguExclusion{Path: "/a/b", Rule: rule, Field: "ARGS.text"}, 1},
		"the path":               {[]string{"REQUEST_URI"}, FuguExclusion{Path: "/a/b", Rule: rule}, 0},
		"below a path":           {nil, FuguExclusion{Path: "/a/*", Rule: rule}, 0},
		"another path":           {nil, FuguExclusion{Path: "/a", Rule: rule}, 1},
		"another rule":           {nil, FuguExclusion{Path: "/a/b", Rule: "native_rule:1"}, 1},
		"a field of no variable": {nil, FuguExclusion{Path: "/a/b", Rule: rule, Field: "ARGS.text"}, 1},
	} {
		if got := fuguActiveRules("/a/b", []FuguMatch{{rule, c.variables}}, []FuguExclusion{c.skipped}); len(got) != c.left {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestTryingStrict(t *testing.T) {
	r := &impactRig{fuguRig: newFuguRig(t)}
	ctx := context.Background()
	r.set("block", nil)
	if err := r.orch.TryFuguStrict(ctx, "s", "a"); !errors.As(err, new(ErrFuguImpact)) {
		t.Fatalf("without Fugu on the node: %v", err)
	}
	r.install("a")
	request := func() (strict bool, until int64) {
		t.Helper()
		r.settle("a")
		var p fuguPolicy
		if err := json.Unmarshal([]byte(r.policy("a")), &p); err != nil {
			t.Fatal(err)
		}
		return r.nodes["a"].Strict, p.Services["web"].TryStrictUntil
	}
	try := func() {
		t.Helper()
		if err := r.orch.TryFuguStrict(ctx, "s", "a"); err != nil {
			t.Fatal(err)
		}
		r.orch.RequestFuguChange("a")
	}
	if strict, until := request(); strict || until != 0 || strings.Contains(r.policy("a"), "try_strict") {
		t.Fatalf("an older Fugu would refuse this policy: %s", r.policy("a"))
	}
	r.caught("strict_would_block", "192.0.2.1", "/early", sqlInText, 0)
	if got := r.impact(); got.Of != "strict" || got.Since != nil || got.Requests != 0 {
		t.Errorf("before a trial: %+v", got)
	}

	try()
	if strict, until := request(); !strict || time.Until(time.Unix(until, 0)) < FuguStrictTrial-time.Minute {
		t.Errorf("the node got strict=%v until %d", strict, until)
	}
	r.caught("strict_would_block", "192.0.2.1", "/posts/edit", sqlInText, 0)
	r.caught("strict_body_too_large", "192.0.2.1", "/import", "[]", 0)
	r.caught("strict_would_block", "192.0.2.1", "/tako-test-ABC/", sqlInText, 0)
	r.caught("blocked", "192.0.2.1", "/.env", envFile, 0)
	if got := r.impact(); got.Requests != 2 || got.Since == nil || got.Until == nil {
		t.Errorf("during a trial: %+v", got)
	}
	// They are no attacks: no list, figure or report has them.
	if all, err := r.orch.FuguEvents(ctx, FuguFilter{}, 50); err != nil || len(all) != 1 || all[0].Action != "blocked" {
		t.Errorf("%+v %v", all, err)
	}
	r.set("block", func(s *FuguSettings) { s.Ban = "4h" })
	if got := r.impact(); got.Requests != 2 || got.Until == nil {
		t.Errorf("another setting ended the trial: %+v", got)
	}

	// The week is over.
	r.exec(`UPDATE service_fugu SET strict_until = 1`)
	r.caught("strict_would_block", "192.0.2.2", "/late", sqlInText, 0)
	if strict, until := request(); strict || until != 0 {
		t.Errorf("after the trial the node still has strict=%v until %d", strict, until)
	}
	if got := r.impact(); got.Requests != 3 || got.Until != nil {
		t.Errorf("after a trial: %+v", got)
	}
	if _, err := r.orch.ForgetFuguAddress(ctx, netip.MustParseAddr("192.0.2.2")); err != nil || r.impact().Requests != 2 {
		t.Errorf("a forgotten address is still there: %v", err)
	}

	try()
	if got := r.impact(); got.Requests != 0 || got.Until == nil {
		t.Errorf("a new trial begins with the finds of the last: %+v", got)
	}
	r.caught("strict_would_block", "192.0.2.1", "/posts/edit", sqlInText, 0)
	if err := r.orch.StopFuguStrictTrial(ctx, "s"); err != nil {
		t.Fatal(err)
	}
	r.orch.RequestFuguChange("a")
	if strict, _ := request(); strict || r.impact().Requests != 1 {
		t.Errorf("stopped: strict=%v %+v", strict, r.impact())
	}

	try()
	r.caught("strict_would_block", "192.0.2.1", "/posts/edit", sqlInText, 0)
	r.set("monitor", nil)
	if r.set("block", nil); r.impact().Since != nil || r.str("SELECT COUNT(*) FROM fugu_strict_finds") != "0" {
		t.Errorf("the trial outlives a change of the mode: %+v", r.impact())
	}
	if err := r.orch.SetFuguSettings(ctx, "s", FuguSettings{Mode: "monitor", Profile: "standard"}); err != nil {
		t.Fatal(err)
	}
	if err := r.orch.TryFuguStrict(ctx, "s", "a"); !errors.As(err, new(ErrFuguImpact)) {
		t.Errorf("in monitor mode: %v", err)
	}
}

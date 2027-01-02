package orchestrator

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// caught is the line of Fugu about a sample.
func caught(i int, action, rule string) fuguLine {
	return fuguLine{ID: fmt.Sprint("E", i), Action: action, Service: "web", Path: "/tako-test-X/" + fuguSamples[i].path, Rules: json.RawMessage(`[{"name":"` + rule + `"}]`)}
}

func TestResultsOfSamplesSayWhy(t *testing.T) {
	const env, sqli, xss = "crowdsecurity/vpatch-env-access", "native_rule:942100", "native_rule:941100"
	block := func(rules ...string) (out []fuguLine) {
		for i, r := range rules {
			out = append(out, caught(i, "blocked", r))
		}
		return out
	}
	rule := func(action, field, is, value string) []FuguRule {
		return []FuguRule{{ID: "R", Name: "Mine", Action: action, Enabled: true, Any: [][]FuguCondition{{{Field: field, Is: is, Value: value}}}}}
	}
	answers := func(status int, state string) []fuguAnswer {
		a := fuguAnswer{Status: status, State: state}
		return []fuguAnswer{a, a, a}
	}
	for name, tc := range map[string]struct {
		mode, profile string
		lines         []fuguLine
		change        func(*fuguTrial)
		want          string // the results, and the reason of the first
	}{
		"block, strict":     {"block", "strict", block(env, sqli, xss), nil, "blocked blocked blocked: "},
		"block, standard":   {"block", "standard", block(env), nil, "blocked expected expected: "},
		"monitor, standard": {"monitor", "standard", []fuguLine{caught(0, "would_block", env)}, nil, "caught expected expected: "},
		"monitor, strict":   {"monitor", "strict", []fuguLine{caught(0, "would_block", env), caught(1, "would_block", sqli), caught(2, "would_block", xss)}, nil, "caught caught caught: "},
		"a 403 of the service proves nothing": {"block", "standard", nil, func(t *fuguTrial) { t.answers = answers(403, "") },
			"missed untested untested: Fugu logged nothing about it, and the answer was 403. Deploy the service again, so that its route leads to Fugu."},
		"strict finds only one": {"block", "strict", block(env), nil, "blocked missed missed: "},
		"an allow rule": {"block", "strict", nil, func(t *fuguTrial) { t.rules = rule("allow", "host", "equal", "WEB.test") },
			`missed missed missed: Your rule "Mine" lets it in without a check.`},
		"an allow rule on the node's address": {"block", "strict", nil, func(t *fuguTrial) { t.rules = rule("allow", "ip", "in", "172.16.0.0/12") },
			`missed missed missed: Your rule "Mine" lets it in without a check.`},
		"a rule for another path": {"block", "strict", block(env, sqli, xss), func(t *fuguTrial) { t.rules = rule("allow", "path", "below", "/api") }, "blocked blocked blocked: "},
		"a watch rule": {"block", "strict", []fuguLine{caught(0, "would_block", env), caught(1, "would_block", sqli), caught(2, "would_block", xss)},
			func(t *fuguTrial) { t.rules = rule("watch", "method", "equal", "GET") }, `caught caught caught: Your rule "Mine" lets it in and only logs it.`},
		"a deny rule": {"block", "standard", block("fugu:R", "fugu:R", "fugu:R"), func(t *fuguTrial) { t.rules = rule("deny", "path", "contains", "tako-test") },
			`blocked blocked blocked: Your rule "Mine" denied it, so CrowdSec did not check it.`},
		"a deny rule on the node's address": {"block", "standard", nil, func(t *fuguTrial) {
			t.rules, t.answers = rule("deny", "ip", "in", "172.18.0.9/32"), answers(403, "banned")
		}, `untested untested untested: Your rule "Mine" denies the address of the node, 172.18.0.9.`},
		"a banned address": {"block", "strict", nil, func(t *fuguTrial) { t.answers = answers(403, "banned") },
			"untested untested untested: The address of the node, 172.18.0.9, is banned from this service."},
		"a skipped rule": {"block", "standard", nil, func(t *fuguTrial) { t.settings.Exclusions = []FuguExclusion{{Path: "/*", Rule: env}} },
			"missed untested untested: You skip the rule " + env + " on /*."},
		"CrowdSec is down":       {"block", "strict", nil, func(t *fuguTrial) { t.node.Health = "engine_down" }, "missed missed missed: Let in without a check: CrowdSec is down."},
		"Fugu is down, standard": {"block", "standard", nil, func(t *fuguTrial) { t.node.Health = "down" }, "missed untested untested: Let in without a check: Fugu is down."},
		"CrowdSec goes down now": {"monitor", "strict", []fuguLine{caught(0, "engine_unavailable", "")}, func(t *fuguTrial) { t.node.Health = "engine_down" }, "missed missed missed: Let in without a check: CrowdSec is down."},
		"CrowdSec is slow":       {"block", "standard", []fuguLine{caught(0, "engine_timeout_blocked", "")}, nil, "untested untested untested: Refused without a check: CrowdSec took too long to answer."},
		"down, and it fails closed": {"block", "strict", nil, func(t *fuguTrial) {
			t.settings.FailClosed, t.node.Health, t.answers = true, "down", answers(503, "")
		}, "untested untested untested: Refused without a check: Fugu is down."},
		"the password of the domain": {"block", "strict", nil, func(t *fuguTrial) { t.domain.BasicAuth, t.answers = "[{}]", answers(401, "") },
			"untested untested untested: The password of the domain answered before Fugu."},
		"a 401 of the service": {"block", "strict", nil, func(t *fuguTrial) { t.answers = answers(401, "") },
			"missed missed missed: Fugu logged nothing about it, and the answer was 401. Deploy the service again, so that its route leads to Fugu."},
		"the rate limit": {"block", "strict", nil, func(t *fuguTrial) { t.limited, t.answers = true, answers(429, "") },
			"untested untested untested: The rate limit of the service answered before Fugu."},
		"no answer": {"block", "strict", nil, func(t *fuguTrial) {
			t.answers = []fuguAnswer{{Error: "refused"}, {Error: "refused"}, {Error: "refused"}}
		},
			"untested untested untested: No answer: refused"},
	} {
		t.Run(name, func(t *testing.T) {
			trial := fuguTrial{
				settings: FuguSettings{Mode: tc.mode, Profile: tc.profile}, service: "s", host: "web.test", base: "/tako-test-X/",
				from: netip.MustParseAddr("172.18.0.9"), node: FuguNode{Health: "running"}, lines: tc.lines, answers: answers(404, ""),
			}
			if tc.change != nil {
				tc.change(&trial)
			}
			var results []string
			out := trial.results()
			for _, s := range out {
				results = append(results, s.Result)
			}
			if name == "a skipped rule" && out[1].Reason != "Standard does not look for it." {
				t.Errorf("SQL injection: %s", out[1].Reason)
			}
			if got := strings.Join(results, " ") + ": " + out[0].Reason; got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

// fuguTestRig answers a test with these lines of Fugu, where MARK stands for the path.
func fuguTestRig(t *testing.T, lines ...fuguLine) (r *fuguRig, asked *[]string) {
	r = newFuguRig(t)
	asked = &[]string{}
	usual := r.moveRig.fugu
	r.moveRig.fugu = func(node, action string) (string, bool) {
		raw, ok := strings.CutPrefix(action, "fugu-test:")
		if !ok {
			return usual(node, action)
		}
		*asked = append(*asked, raw)
		var in struct{ Mark string }
		_ = json.Unmarshal([]byte(raw), &in)
		log := []fuguLine{}
		for _, l := range lines {
			l.Path = strings.Replace(l.Path, "/tako-test-X/", in.Mark, 1)
			log = append(log, l)
			// The heartbeat can come before the answer.
			r.heartbeat(l)
		}
		out, _ := json.Marshal(map[string]any{"from": "172.18.0.9", "status": "running", "log": log,
			"answers": []fuguAnswer{{Status: 403}, {Status: 404}, {Status: 404}}})
		return string(out), true
	}
	r.install("a")
	return r, asked
}

func (r *fuguRig) heartbeat(lines ...fuguLine) {
	r.t.Helper()
	req := &takov1.HeartbeatRequest{FuguStatus: "running"}
	for _, l := range lines {
		l.TS = time.Now()
		raw, _ := json.Marshal(l)
		req.FuguLog = append(req.FuguLog, raw)
	}
	if err := r.orch.recordFugu(r.t.Context(), "a", req); err != nil {
		r.t.Error(err)
	}
}

func (r *fuguRig) events() int {
	r.t.Helper()
	var n int
	if err := r.orch.db.QueryRow("SELECT COUNT(*) FROM fugu_events").Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

func TestSamplesAreNoEvents(t *testing.T) {
	sample := caught(0, "blocked", "crowdsecurity/vpatch-env-access")
	sample.ClientIP = "172.18.0.9"
	r, asked := fuguTestRig(t, sample)
	r.set("block", nil)
	r.settle("a")
	srv, err := r.orch.queries.GetServiceByID(t.Context(), "s")
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.orch.TestFugu(t.Context(), srv)
	if err != nil || out.Domain != "web.test" || out.Samples[0].Result != "blocked" || out.Samples[1].Result != "expected" {
		t.Fatalf("%+v %v", out, err)
	}
	var in struct {
		Host, Mark string
		TLS        bool
		Paths      []string
	}
	if err := json.Unmarshal([]byte((*asked)[0]), &in); err != nil || in.Host != "web.test" || !in.TLS || len(in.Paths) != 3 {
		t.Fatalf("sent %s", (*asked)[0])
	}
	sample.Path = in.Paths[0]
	r.heartbeat(sample) // or after it, or twice
	if n := r.events(); n != 0 {
		t.Errorf("%d samples were stored", n)
	}
	// Somebody read the path in an access log.
	sample.ID = "attack"
	r.heartbeat(sample)
	if n := r.events(); n != 1 {
		t.Errorf("an attack with the path of a test left %d events", n)
	}

	if _, err := r.orch.TestFugu(t.Context(), srv); err == nil || !strings.Contains(err.Error(), "wait 30 seconds") || len(*asked) != 1 {
		t.Errorf("a second test at once = %v", err)
	}
}

func TestATestSaysWhyItCannotStart(t *testing.T) {
	r, asked := fuguTestRig(t)
	refused := func(want string, change func(*db.Service)) {
		t.Helper()
		srv, err := r.orch.queries.GetServiceByID(t.Context(), "s")
		if err != nil {
			t.Fatal(err)
		}
		if change != nil {
			change(&srv)
		}
		if _, err := r.orch.TestFugu(t.Context(), srv); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
	refused("Fugu is off", nil)
	r.set("monitor", nil)
	r.settle("a")
	refused("maintenance", func(s *db.Service) { s.MaintenanceMode = 1 })
	refused("does not run", func(s *db.Service) { s.Status = "stopped" })
	refused("database", func(s *db.Service) { s.Type = "database" })
	refused("not installed", func(s *db.Service) { s.NodeID = "b" })
	if len(*asked) != 0 {
		t.Errorf("the node was asked: %v", *asked)
	}
}

// Nothing may answer before Fugu, and a path of the domain is not the one that Fugu sees.
func TestATestTakesAnOpenDomain(t *testing.T) {
	r, asked := fuguTestRig(t)
	r.set("block", func(s *FuguSettings) {
		s.Exclusions = []FuguExclusion{{Path: "/v2/*", Rule: "crowdsecurity/vpatch-env-access"}}
	})
	r.settle("a")
	r.exec(`UPDATE service_domains SET basic_auth = '[{"username":"a","hash":"b"}]'`)
	r.exec(`INSERT INTO service_domains (id, service_id, domain, ssl, path, internal_path) VALUES ('d2', 's', 'api.test', 0, '/api', '/v2')`)
	srv, err := r.orch.queries.GetServiceByID(t.Context(), "s")
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.orch.TestFugu(t.Context(), srv)
	if err != nil || out.Domain != "api.test" || !strings.Contains(out.Samples[0].Reason, "on /v2/*") {
		t.Errorf("%+v %v", out, err)
	}
	if !strings.Contains((*asked)[0], `"/api/tako-test-`) || !strings.Contains((*asked)[0], `"tls":false`) {
		t.Errorf("sent %s", (*asked)[0])
	}
}

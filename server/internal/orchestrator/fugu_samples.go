package orchestrator

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"gettako.dev/tako/internal/store/db"
)

// fuguSample is a harmless request that CrowdSec takes for an attack. Its path leads to no page.
type fuguSample struct {
	name, path, query string
	// rules are how the names of those begin that find it.
	rules []string
	// strict says that only the strict profile has them.
	strict bool
}

// The first one shows whether requests reach Fugu and CrowdSec at all.
var fuguSamples = []fuguSample{
	{name: "known_hole", path: ".env", rules: []string{"crowdsecurity/vpatch-env-access", "native_rule:930"}},
	{name: "sql_injection", path: "sql", query: "?id=1%27%20OR%20%271%27=%271", rules: []string{"native_rule:942"}, strict: true},
	{name: "cross_site_scripting", path: "xss", query: "?q=%3Cscript%3Ealert(1)%3C/script%3E", rules: []string{"native_rule:941"}, strict: true},
}

// FuguTestPause keeps the samples below the 10 matches in a minute that ban an address: three tests
// have nine.
const FuguTestPause = 30 * time.Second

// FuguTest is what Fugu did with sample attacks on a service.
type FuguTest struct {
	// Domain is the one that was asked for.
	Domain  string `json:"domain"`
	Mode    string `json:"mode"`
	Profile string `json:"profile"`
	// DomainProblem is why visitors of the domain may not get to this node. The samples start on it.
	DomainProblem string             `json:"domainProblem,omitempty"`
	Samples       []FuguSampleResult `json:"samples"`
}

type FuguSampleResult struct {
	// Name is known_hole, sql_injection or cross_site_scripting.
	Name string `json:"name"`
	// Result is blocked, caught when it was let through on purpose, expected when the standard profile
	// does not look for it, missed, or untested when something else answered first.
	Result string `json:"result"`
	// Reason is why, where the result alone does not say it.
	Reason string `json:"reason,omitempty"`
}

// ErrFuguTest is why there can be no test now.
type ErrFuguTest string

func (e ErrFuguTest) Error() string { return string(e) }

// fuguTests knows the requests that are samples, so that no list, figure or report counts them.
type fuguTests struct {
	mu   sync.Mutex
	last map[string]time.Time // by service
	// marks has part of the path of a running test, and the ids of the events of those before. An id
	// hides nothing else, so a path that somebody finds in an access log is of no use.
	marks map[string]time.Time
}

// start returns a new mark, or how long the service has to wait for one.
func (t *fuguTests) start(serviceID string, now time.Time) (mark string, wait time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if wait := FuguTestPause - now.Sub(t.last[serviceID]); wait > 0 {
		return "", wait
	}
	if t.last == nil {
		t.last, t.marks = map[string]time.Time{}, map[string]time.Time{}
	}
	for mark, at := range t.marks {
		if now.Sub(at) > 24*time.Hour { // the last heartbeat with them is long over
			delete(t.marks, mark)
		}
	}
	mark = "/tako-test-" + rand.Text() + "/"
	t.last[serviceID], t.marks[mark] = now, now
	return mark, 0
}

// end leaves only the ids.
func (t *fuguTests) end(mark string, lines []fuguLine) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, l := range lines {
		t.marks[l.ID] = t.marks[mark]
	}
	delete(t.marks, mark)
}

// ours says whether a line of Fugu is about a sample.
func (t *fuguTests) ours(id, path string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.marks[id]; ok && id != "" {
		return true
	}
	start := strings.Index(path, "/tako-test-")
	if start < 0 {
		return false
	}
	end := strings.IndexByte(path[start+1:], '/')
	if end < 0 {
		return false
	}
	_, ok := t.marks[path[start:start+1+end+1]]
	return ok
}

// fuguAnswer is what the agent says about a sample.
type fuguAnswer struct {
	Status int    `json:"status"`
	State  string `json:"state"`
	Error  string `json:"error"`
}

// fuguTrial is all that decides about the results of a test.
type fuguTrial struct {
	settings FuguSettings
	rules    []FuguRule
	service  string
	domain   db.ServiceDomain
	host     string
	from     netip.Addr
	// base is the path of the samples as Fugu sees it.
	base    string
	limited bool
	node    FuguNode
	answers []fuguAnswer
	lines   []fuguLine
}

// TestFugu sends sample attacks to a service through Traefik on its node, and says what Fugu did.
func (o *Orchestrator) TestFugu(ctx context.Context, srv db.Service) (FuguTest, error) {
	t := fuguTrial{service: srv.ID}
	var err error
	if t.settings, _, err = o.FuguSettings(ctx, srv.ID); err != nil {
		return FuguTest{}, err
	}
	node, err := o.FuguNode(ctx, srv.NodeID)
	if err != nil {
		return FuguTest{}, err
	}
	switch {
	case srv.Type == "database":
		return FuguTest{}, ErrFuguTest("a database has no web requests that Fugu could check")
	case t.settings.Mode == "off":
		return FuguTest{}, ErrFuguTest("Fugu is off for this service. Choose Monitor or Block first")
	case !node.Installed:
		return FuguTest{}, ErrFuguTest("Fugu is not installed on the node of this service")
	case node.Applying:
		return FuguTest{}, ErrFuguTest("the last change is still on its way to the node. Try again once it is there")
	case srv.MaintenanceMode != 0:
		return FuguTest{}, ErrFuguTest("the service is in maintenance, and that page answers before Fugu")
	case !o.routed(ctx, srv):
		return FuguTest{}, ErrFuguTest("the service does not run")
	}
	if t.rules, err = o.FuguRules(ctx); err != nil {
		return FuguTest{}, err
	}
	limit, err := o.RateLimit(ctx, srv.ID)
	if err != nil {
		return FuguTest{}, err
	}
	t.limited = limit != RateLimit{}
	if t.domain, err = o.fuguTestDomain(ctx, srv); err != nil {
		return FuguTest{}, err
	}
	t.host = strings.Replace(t.domain.Domain, "*.", "tako-test.", 1)

	mark, wait := o.fuguTests.start(srv.ID, time.Now())
	if wait > 0 {
		return FuguTest{}, ErrFuguTest(fmt.Sprintf("wait %d seconds before the next test, so that the samples ban nobody", int(wait/time.Second)+1))
	}
	before, seen := "", ""
	if p, ok := pathRouteOf(t.domain, IsCompose(srv)); ok {
		before, seen = "/"+strings.Trim(p.Path, "/"), strings.TrimRight("/"+strings.Trim(p.InternalPath, "/"), "/")
	}
	t.base = seen + mark
	paths := make([]string, len(fuguSamples))
	for i, s := range fuguSamples {
		paths[i] = before + mark + s.path + s.query
	}
	request, err := json.Marshal(map[string]any{
		"host": t.host, "mark": mark, "paths": paths,
		"tls": t.domain.Ssl != 0 && !IsWildcardDNSHost(t.host) && WhyNoCertificate(t.domain.Domain) == "",
	})
	if err != nil {
		return FuguTest{}, err
	}
	msg, err := o.DispatchContainerActionWithResult(ctx, srv.NodeID, "tako-fugu", "fugu-test:"+string(request), time.Minute)
	if err != nil {
		if strings.HasPrefix(err.Error(), "unsupported action") {
			return FuguTest{}, ErrFuguTest("the agent of this node is too old for the test. Update it first")
		}
		return FuguTest{}, err
	}
	var report struct {
		From    string       `json:"from"`
		Answers []fuguAnswer `json:"answers"`
		Log     []fuguLine   `json:"log"`
		Status  string       `json:"status"`
	}
	if err := json.Unmarshal([]byte(msg), &report); err != nil {
		return FuguTest{}, fmt.Errorf("unexpected answer from the agent: %w", err)
	}
	if len(report.Answers) != len(fuguSamples) {
		return FuguTest{}, errors.New("unexpected answer from the agent")
	}
	o.fuguTests.end(mark, report.Log)
	t.answers, t.lines = report.Answers, report.Log
	t.from, _ = netip.ParseAddr(report.From) // without it, no rule on addresses holds
	// An outage that the samples found can be in the database by now.
	if t.node, err = o.FuguNode(ctx, srv.NodeID); err != nil {
		return FuguTest{}, err
	}
	switch report.Status {
	case "fugu is not running":
		t.node.Health = "down"
	case "crowdsec is not running":
		t.node.Health = "engine_down"
	}
	return FuguTest{Domain: t.host, Mode: t.settings.Mode, Profile: t.settings.Profile, Samples: t.results()}, nil
}

// fuguTestDomain prefers a domain where nothing answers before Fugu, and then the primary one.
func (o *Orchestrator) fuguTestDomain(ctx context.Context, srv db.Service) (db.ServiceDomain, error) {
	domains, err := o.queries.ListServiceDomains(ctx, srv.ID)
	if err != nil {
		return db.ServiceDomain{}, err
	}
	if len(domains) == 0 {
		return db.ServiceDomain{Domain: o.canonicalDomain(ctx, srv)}, nil
	}
	rank := func(d db.ServiceDomain) (n int) {
		if d.BasicAuth != "" {
			n += 4
		}
		if strings.HasPrefix(d.Domain, "*.") {
			n += 2
		}
		if d.IsPrimary == 0 {
			n++
		}
		return n
	}
	return slices.MinFunc(domains, func(a, b db.ServiceDomain) int { return cmp.Compare(rank(a), rank(b)) }), nil
}

func (t fuguTrial) results() []FuguSampleResult {
	out := make([]FuguSampleResult, len(fuguSamples))
	for i, s := range fuguSamples {
		due := !s.strict || t.settings.Profile == "strict"
		out[i].Name = s.name
		if line := t.line(s); line != nil {
			out[i].Result, out[i].Reason = t.logged(*line)
		} else if !due && (out[0].Result == "blocked" || out[0].Result == "caught") {
			// The first sample went the same way, so CrowdSec looked at this one too.
			out[i].Result = "expected"
		} else {
			out[i].Result, out[i].Reason = t.unseen(s, t.answers[i])
		}
		if !due && out[i].Result == "missed" {
			out[i].Result = "untested" // it may pass
		}
	}
	return out
}

// line is what Fugu logged about a sample.
func (t fuguTrial) line(s fuguSample) *fuguLine {
	for i, l := range t.lines {
		if l.Action != "banned" && l.Action != "would_ban" && strings.HasSuffix(l.Path, "/"+s.path) {
			return &t.lines[i]
		}
	}
	return nil
}

// fuguUnchecked is why Fugu had no verdict, by the action in its log.
var fuguUnchecked = map[string]string{
	"engine_timeout":     "CrowdSec took too long to answer",
	"engine_unavailable": "CrowdSec is down",
	"memory_full":        "Fugu had no memory left",
}

// logged tells from the log of Fugu.
func (t fuguTrial) logged(l fuguLine) (result, reason string) {
	own := ""
	var matches []FuguMatch
	_ = json.Unmarshal(l.Rules, &matches) // none when there was no verdict
	for _, m := range matches {
		if id, ok := strings.CutPrefix(m.Name, "fugu:"); ok {
			own = t.ruleName(id)
		}
	}
	switch l.Action {
	case "blocked":
		if own != "" {
			reason = "Your rule " + own + " denied it, so CrowdSec did not check it."
		}
		return "blocked", reason
	case "would_block":
		if own != "" {
			return "caught", "Your rule " + own + " would deny it, so CrowdSec did not check it."
		}
		if r := t.decides(l.Path); r != nil && r.Action == "watch" && t.settings.Mode == "block" {
			reason = "Your rule " + t.ruleName(r.ID) + " lets it in and only logs it."
		}
		return "caught", reason
	}
	action, refused := strings.CutSuffix(l.Action, "_blocked")
	why := cmp.Or(fuguUnchecked[action], "Fugu logged "+l.Action)
	if refused {
		return "untested", "Refused without a check: " + why + "."
	}
	return "missed", "Let in without a check: " + why + "."
}

// unseen finds out why Fugu logged nothing about a sample.
func (t fuguTrial) unseen(s fuguSample, a fuguAnswer) (result, reason string) {
	rule := t.decides(t.base + s.path)
	switch {
	case a.Error != "":
		return "untested", "No answer: " + a.Error
	case a.Status == 429 && t.limited:
		return "untested", "The rate limit of the service answered before Fugu."
	case a.Status == 401 && t.domain.BasicAuth != "":
		return "untested", "The password of the domain answered before Fugu."
	case a.State == "banned" && rule != nil && rule.Action == "deny":
		return "untested", "Your rule " + t.ruleName(rule.ID) + " denies the address of the node, " + t.from.String() + "."
	case a.State == "banned":
		return "untested", "The address of the node, " + t.from.String() + ", is banned from this service."
	}
	down := map[string]string{"down": "Fugu is down", "engine_down": "CrowdSec is down"}[t.node.Health]
	switch {
	case down != "" && a.Status == 503 && t.settings.FailClosed:
		return "untested", "Refused without a check: " + down + "."
	case down != "":
		return "missed", "Let in without a check: " + down + "."
	case rule != nil && rule.Action == "allow":
		return "missed", "Your rule " + t.ruleName(rule.ID) + " lets it in without a check."
	}
	for _, e := range t.settings.Exclusions {
		finds := slices.ContainsFunc(s.rules, func(name string) bool { return strings.HasPrefix(e.Rule, name) })
		if below, ok := strings.CutSuffix(e.Path, "*"); ok && finds && strings.HasPrefix(t.base, below) {
			return "missed", "You skip the rule " + e.Rule + " on " + e.Path + "."
		}
	}
	if s.strict && t.settings.Profile != "strict" {
		return "untested", "Standard does not look for it."
	}
	reason = fmt.Sprintf("Fugu logged nothing about it, and the answer was %d. ", a.Status)
	return "missed", reason + cmp.Or(t.node.Error, "Deploy the service again, so that its route leads to Fugu.")
}

// decides returns the rule of the operator that Fugu takes for a sample.
func (t fuguTrial) decides(path string) *FuguRule {
	return fuguDecidesOn(t.rules, t.service, fuguSeen{ip: t.from, method: "GET", host: t.host, path: path, agent: fuguTestAgent})
}

// fuguTestAgent is what the agent sends.
const fuguTestAgent = "Mozilla/5.0 (compatible; Tako)"

func (t fuguTrial) ruleName(id string) string {
	for _, r := range t.rules {
		if r.ID == id {
			return fmt.Sprintf("%q", r.Name)
		}
	}
	return id
}

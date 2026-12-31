package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func fuguIP(is string, not bool, value string) FuguCondition {
	return FuguCondition{Field: "ip", Is: is, Not: not, Value: value}
}

func fuguTestRule(name, action string, conditions ...FuguCondition) FuguRuleChange {
	return FuguRuleChange{FuguRule: FuguRule{Name: name, Action: action, Enabled: true, Any: [][]FuguCondition{conditions}}}
}

func TestRulesReachTheirNodesInOrder(t *testing.T) {
	r := newFuguRig(t)
	ctx := context.Background()
	const own = "203.0.113.50"
	r.set("block", nil)
	for _, node := range []string{"a", "b"} {
		r.install(node)
		r.settle(node)
		if p := r.policy(node); strings.Contains(p, "rules") {
			t.Errorf("an older Fugu refuses %s", p)
		}
	}
	save := func(in FuguRuleChange) string {
		t.Helper()
		id, found, err := r.orch.SaveFuguRule(ctx, in, own)
		if err != nil || !found {
			t.Fatalf("%s: %v %v", in.Name, found, err)
		}
		return id
	}
	names := func() (out []string) {
		t.Helper()
		list, err := r.orch.FuguRules(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, rule := range list {
			out = append(out, rule.Name)
		}
		return out
	}
	policy := func(node string) (p fuguPolicy) {
		t.Helper()
		if err := r.orch.SyncAllFugu(ctx); err != nil {
			t.Fatal(err)
		}
		r.settle(node)
		if err := json.Unmarshal([]byte(r.policy(node)), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}

	hour, first := 60, 0
	scanner := fuguTestRule("Scanners", "deny", FuguCondition{Field: "user_agent", Is: "contains", Value: " sqlmap "})
	scanner.ServiceID = "s"
	save(scanner)
	ban := fuguTestRule("Network", "deny", fuguIP("in", false, "203.0.113.9/24"))
	ban.Minutes = &hour
	if _, _, err := r.orch.SaveFuguRule(ctx, ban, own); err == nil || !strings.Contains(err.Error(), "your own address") {
		t.Fatal(err)
	}
	office := fuguTestRule("Office", "watch", fuguIP("equal", false, own))
	office.Any = append(office.Any, []FuguCondition{fuguIP("in", false, " 2001:db8::5/64 ")})
	office.Position = &first
	officeID := save(office)
	banID := save(ban)
	if got := names(); !slices.Equal(got, []string{"Office", "Scanners", "Network"}) {
		t.Fatal(got)
	}

	a, b := policy("a"), policy("b")
	if len(a.Rules) != 3 || len(b.Rules) != 2 {
		t.Fatalf("a has %+v, b %+v", a.Rules, b.Rules)
	}
	if got := a.Rules[0]; got.Action != "watch" || got.Service != "" || got.Any[0][0].Is != "in" || got.Any[0][0].Values[0] != own+"/32" || got.Any[1][0].Values[0] != "2001:db8::/64" {
		t.Errorf("office: %+v", got)
	}
	if got := a.Rules[1]; got.Service != "web" || !slices.Equal(got.Any[0][0].Values, []string{"sqlmap"}) {
		t.Errorf("scanners: %+v", got)
	}
	left := time.Until(time.Unix(a.Rules[2].Until, 0))
	if got := a.Rules[2]; got.Any[0][0].Values[0] != "203.0.113.0/24" || left < 59*time.Minute || left > 61*time.Minute {
		t.Errorf("network: %+v", got)
	}

	// Without minutes the end stays, and without a position the place.
	ban.ID, ban.Minutes, ban.Name = banID, nil, "Renamed"
	save(ban)
	if p := policy("a"); p.Rules[2].Until != a.Rules[2].Until {
		t.Error("the end moved")
	}
	ban.Minutes, ban.Position = &first, &first
	ban.Enabled = false
	save(ban)
	if got := names(); !slices.Equal(got, []string{"Renamed", "Office", "Scanners"}) {
		t.Error(got)
	}
	if p := policy("a"); len(p.Rules) != 2 {
		t.Errorf("one that is off was sent: %+v", p.Rules)
	}
	ban.Enabled = true
	if _, _, err := r.orch.SaveFuguRule(ctx, ban, own); err == nil {
		t.Error("switched on before the rule that lets me in")
	}

	for _, want := range []bool{true, false} {
		if ok, err := r.orch.RemoveFuguRule(ctx, officeID); ok != want || err != nil {
			t.Error(ok, err)
		}
	}
	if _, found, err := r.orch.SaveFuguRule(ctx, FuguRuleChange{FuguRule: FuguRule{ID: "gone", Name: "x", Action: "allow", Any: [][]FuguCondition{{fuguIP("in", false, own)}}}}, own); found || err != nil {
		t.Error(found, err)
	}
	r.exec(`UPDATE fugu_rules SET enabled = 1, until = 1 WHERE name = 'Renamed'`)
	if got, p := names(), policy("a"); !slices.Equal(got, []string{"Scanners"}) || len(p.Rules) != 1 {
		t.Errorf("after the end: %v, %+v", got, p.Rules)
	}
	r.exec(`DELETE FROM services WHERE id = 's'`)
	if got := names(); len(got) != 0 {
		t.Errorf("the rule outlived its service: %v", got)
	}
}

func TestAnOrderIsSavedAsAWhole(t *testing.T) {
	r := newFuguRig(t)
	ctx := context.Background()
	const own = "203.0.113.50"
	save := func(in FuguRuleChange) string {
		t.Helper()
		id, _, err := r.orch.SaveFuguRule(ctx, in, own)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	office := save(fuguTestRule("Office", "allow", fuguIP("equal", false, own)))
	network := save(fuguTestRule("Network", "deny", fuguIP("in", false, "203.0.113.0/24")))
	path := save(fuguTestRule("Path", "deny", FuguCondition{Field: "path", Is: "below", Value: "/admin"}))
	is := func(want ...string) {
		t.Helper()
		list, err := r.orch.FuguRules(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, rule := range list {
			got = append(got, rule.ID)
		}
		if !slices.Equal(got, want) {
			t.Errorf("order %v, want %v", got, want)
		}
	}
	first := []string{office, network, path}
	if err := r.orch.OrderFuguRules(ctx, first, []string{path, office, network}, own); err != nil {
		t.Fatal(err)
	}
	is(path, office, network)

	// The second admin still sees the first order.
	if err := r.orch.OrderFuguRules(ctx, first, []string{office, path, network}, own); !errors.Is(err, ErrFuguRulesChanged) {
		t.Error(err)
	}
	now := []string{path, office, network}
	for _, bad := range [][]string{nil, {path, office}, {path, office, office}, {path, office, "gone"}, {path, office, network, network}} {
		if err := r.orch.OrderFuguRules(ctx, now, bad, own); err == nil || !strings.Contains(err.Error(), "every rule once") {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if err := r.orch.OrderFuguRules(ctx, now, []string{path, network, office}, own); err == nil || !strings.Contains(err.Error(), "your own address") {
		t.Error(err)
	}
	is(now...)

	// My address is new, and the rule refuses it already. That must not stop another move.
	const moved = "203.0.113.51"
	if err := r.orch.OrderFuguRules(ctx, now, []string{office, network, path}, moved); err != nil {
		t.Error(err)
	}
	is(first...)
}

func TestARuleMustNotShutOutItsOwner(t *testing.T) {
	r := newFuguRig(t)
	ctx := context.Background()
	const own = "203.0.113.50"
	r.exec(`UPDATE nodes SET public_ip = '198.51.100.20' WHERE id = 'b'`)
	refused := func(in FuguRuleChange, why string) {
		t.Helper()
		if _, _, err := r.orch.SaveFuguRule(ctx, in, own); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%+v = %v, want %q", in.Any, err, why)
		}
	}
	refused(fuguTestRule("x", "deny", fuguIP("equal", false, "::ffff:"+own)), "IPv4")
	refused(fuguTestRule("x", "deny", fuguIP("equal", false, own)), "your own address")
	refused(fuguTestRule("x", "deny", fuguIP("in", false, "0.0.0.0/0")), "your own address")
	refused(fuguTestRule("x", "deny", fuguIP("in", true, "192.0.2.0/24")), "your own address")
	refused(fuguTestRule("x", "deny", fuguIP("in", false, "10.0.0.0/24")), "node alpha")
	refused(fuguTestRule("x", "deny", fuguIP("equal", false, "198.51.100.20")), "node beta")

	// Everybody but the office, for one service, or for one path.
	only := fuguTestRule("x", "deny", fuguIP("in", true, "203.0.113.0/24"))
	only.ServiceID = "s"
	admin := fuguTestRule("x", "deny", fuguIP("in", true, "192.0.2.0/24"), FuguCondition{Field: "path", Is: "below", Value: "/admin"})
	for _, in := range []FuguRuleChange{only, admin} {
		if _, _, err := r.orch.SaveFuguRule(ctx, in, own); err != nil {
			t.Error(err)
		}
	}
	for _, bad := range []FuguRuleChange{
		fuguTestRule("", "deny", fuguIP("in", false, "192.0.2.1")),
		fuguTestRule("x", "drop", fuguIP("in", false, "192.0.2.1")),
		fuguTestRule("x", "deny"),
		fuguTestRule("x", "deny", fuguIP("in", false, "")),
		fuguTestRule("x", "deny", fuguIP("in", false, " ")),
		fuguTestRule("x", "deny", fuguIP("in", false, "example.com")),
		fuguTestRule("x", "deny", fuguIP("equal", false, "192.0.2.0/24")),
		fuguTestRule("x", "deny", fuguIP("group", false, "192.0.2.1")),
		fuguTestRule("x", "deny", FuguCondition{Field: "country", Is: "equal", Value: "ID"}),
		fuguTestRule("x", "deny", FuguCondition{Field: "method", Is: "contains", Value: "GE"}),
		fuguTestRule("x", "deny", FuguCondition{Field: "user_agent", Is: "contains", Value: "ab"}),
		{FuguRule: FuguRule{Name: "x", Action: "deny", Any: [][]FuguCondition{{fuguIP("in", false, "192.0.2.1")}, {}}}},
		{FuguRule: FuguRule{Name: "x", Action: "deny", ServiceID: "gone", Any: [][]FuguCondition{{fuguIP("in", false, "192.0.2.1")}}}},
	} {
		refused(bad, "")
	}
	for _, path := range []string{"/", "//", "/..", "/a/../", "wp-admin", "/a/*", "/a?b", "/a#b", "/%2e", "/;a", `/\`} {
		refused(fuguTestRule("x", "deny", FuguCondition{Field: "path", Is: "below", Value: path}), "must look like")
	}
	long := int(FuguMaxBan/time.Minute) + 1
	for _, minutes := range []int{-1, long} {
		in := fuguTestRule("x", "deny", fuguIP("in", false, "192.0.2.1"))
		in.Minutes = &minutes
		refused(in, "30 days")
	}
}

func TestTheRuleThatDecidesAboutAnAddress(t *testing.T) {
	group := func(c ...FuguCondition) []FuguCondition { return c }
	rules := []FuguRule{
		{ID: "off", Any: [][]FuguCondition{group(fuguIP("in", false, "0.0.0.0/0"))}},
		{ID: "path", Enabled: true, Any: [][]FuguCondition{group(fuguIP("in", false, "0.0.0.0/0"), FuguCondition{Field: "path", Is: "equal", Value: "/"})}},
		{ID: "home", Enabled: true, Any: [][]FuguCondition{group(FuguCondition{Field: "method", Is: "equal", Value: "TRACE"}), group(fuguIP("in", false, "192.0.2.7/32"))}},
		{ID: "shop", Enabled: true, ServiceID: "s", Any: [][]FuguCondition{group(fuguIP("in", false, "192.0.2.0/24"), fuguIP("in", true, "192.0.2.8/32")), group(fuguIP("in", false, "198.51.100.1/32"))}},
	}
	for address, want := range map[string]string{"192.0.2.7": "home", "192.0.2.8": "", "192.0.2.9": "shop", "198.51.100.1": "shop", "203.0.113.1": ""} {
		got := ""
		if r := fuguDecides(rules, "s", netip.MustParseAddr(address)); r != nil {
			got = r.ID
		}
		if got != want {
			t.Errorf("%s: %q, want %q", address, got, want)
		}
	}
	if fuguDecides(rules, "other", netip.MustParseAddr("192.0.2.9")) != nil {
		t.Error("another service")
	}
}

func TestADenyRuleSaysWhyItRefusesNothing(t *testing.T) {
	r := newFuguRig(t)
	ctx := context.Background()
	const own = "203.0.113.50"
	one := fuguTestRule("One", "deny", fuguIP("equal", false, "198.51.100.7"))
	one.ServiceID = "s"
	off := fuguTestRule("Off", "deny", fuguIP("equal", false, "198.51.100.7"))
	off.Enabled = false
	for _, in := range []FuguRuleChange{
		one, off,
		fuguTestRule("All", "deny", fuguIP("equal", false, "198.51.100.7")),
		fuguTestRule("Allowed", "allow", fuguIP("equal", false, "198.51.100.7")),
	} {
		if _, _, err := r.orch.SaveFuguRule(ctx, in, own); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(state, one, all string) {
		t.Helper()
		rules, err := r.orch.FuguRules(ctx)
		if err == nil {
			err = r.orch.DescribeFuguRules(ctx, rules)
		}
		if err != nil {
			t.Fatal(err)
		}
		for i, want := range []string{one, "", all, ""} {
			if (want == "") != (rules[i].Idle == "") || !strings.Contains(rules[i].Idle, want) {
				t.Errorf("%s: %s says %q, not %q", state, rules[i].Name, rules[i].Idle, want)
			}
		}
	}
	r.set("block", nil)
	expect("without Fugu", "not installed", "no service")
	r.install("a")
	r.settle("a")
	expect("block", "", "")
	r.set("monitor", nil)
	expect("monitor", "Monitor", "no service")
	r.set("off", nil)
	expect("off", "off", "no service")
}

func TestTheMatchesOfARuleAreCounted(t *testing.T) {
	r := newFuguRig(t)
	ctx := context.Background()
	id, _, err := r.orch.SaveFuguRule(ctx, fuguTestRule("One", "deny", fuguIP("equal", false, "198.51.100.7")), "")
	if err != nil {
		t.Fatal(err)
	}
	report := func(node, at string, count int) {
		t.Helper()
		line := fmt.Sprintf(`{"ts":"2026-12-31T10:00:%sZ","action":"rule_matches","matches":{%q:%d,"GONE":5}}`, at, id, count)
		if err := r.orch.recordFugu(ctx, node, &takov1.HeartbeatRequest{FuguStatus: "running", FuguLog: [][]byte{[]byte(line)}}); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(count int64, last string) {
		t.Helper()
		rules, err := r.orch.FuguRules(ctx)
		if err == nil {
			err = r.orch.DescribeFuguRules(ctx, rules)
		}
		if err != nil {
			t.Fatal(err)
		}
		at := ""
		if rules[0].LastMatch != nil {
			at = rules[0].LastMatch.Format("05")
		}
		if rules[0].Matches != count || at != last {
			t.Errorf("%d matches, the last at %q, not %d at %q", rules[0].Matches, at, count, last)
		}
	}
	expect(0, "")
	report("a", "10", 3)
	report("a", "10", 3) // the agent did not hear that it arrived
	expect(3, "10")
	report("b", "05", 1)
	report("a", "20", 2)
	expect(6, "20")
	// A change of the rule keeps them.
	change := fuguTestRule("Two", "deny", fuguIP("equal", false, "198.51.100.8"))
	change.ID = id
	if _, _, err := r.orch.SaveFuguRule(ctx, change, ""); err != nil {
		t.Fatal(err)
	}
	expect(6, "20")
}

func TestTheModesOfAllServices(t *testing.T) {
	r := newFuguRig(t)
	ctx := context.Background()
	expect := func(want FuguServiceMode) {
		t.Helper()
		list, err := r.orch.FuguServiceModes(ctx)
		if err != nil || !slices.Contains(list, want) {
			t.Errorf("%+v has no %+v: %v", list, want, err)
		}
	}
	expect(FuguServiceMode{ServiceID: "s", Mode: "off"})
	r.set("block", nil)
	expect(FuguServiceMode{ServiceID: "s", Mode: "block"})
	r.install("a")
	r.settle("a")
	expect(FuguServiceMode{ServiceID: "s", Mode: "block", Installed: true})
}

func TestTheAttacksOfAService(t *testing.T) {
	r := newFuguRig(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	r.addService("a", "quiet")
	add := func(seq int, ago time.Duration, action, attack string) {
		t.Helper()
		if _, err := r.orch.db.Exec(`INSERT INTO fugu_events (seq, id, service_id, at, action, client_ip, method, host, path, rules, attack)
			VALUES (?1, ?1, 's', ?2, ?3, '192.0.2.1', 'GET', 'x', '/', '[]', ?4)`, seq, now.Add(-ago).UnixMilli(), action, attack); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(attacks int, last *time.Time) {
		t.Helper()
		list, err := r.orch.FuguServiceModes(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range list {
			if m.ServiceID == "quiet" && (m.Attacks != 0 || m.LastAttack != nil) {
				t.Errorf("a service without attacks has %+v", m)
			}
			if m.ServiceID != "s" {
				continue
			}
			if m.Attacks != attacks || (m.LastAttack == nil) != (last == nil) || last != nil && !m.LastAttack.Equal(*last) {
				t.Errorf("%+v, want %d and %v", m, attacks, last)
			}
		}
	}
	add(1, 3*time.Hour, "blocked", "fugu:01J") // the operator's own rule
	add(2, 3*time.Hour, "engine_timeout", "")
	expect(0, nil)
	old := now.Add(-25 * time.Hour)
	add(3, 25*time.Hour, "blocked", "native_rule:942")
	expect(0, &old)
	recent := now.Add(-2 * time.Hour)
	add(4, 23*time.Hour, "would_block", "native_rule:942")
	add(5, 2*time.Hour, "blocked", "crowdsecurity/vpatch-env-access")
	add(6, time.Hour, "banned", "crowdsecurity/vpatch-env-access") // it follows the attack
	expect(2, &recent)
}

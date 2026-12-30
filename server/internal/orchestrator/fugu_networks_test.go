package orchestrator

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNetworksForAllServices(t *testing.T) {
	r := newFuguRig(t)
	ctx := context.Background()
	r.exec(`UPDATE nodes SET public_ip = '198.51.100.20' WHERE id = 'b'`)
	r.set("block", nil)
	for _, node := range []string{"a", "b"} {
		r.install(node)
		r.settle(node)
		if p := r.policy(node); strings.Contains(p, "bans") || strings.Contains(p, "allow") {
			t.Errorf("an older Fugu refuses %s", p)
		}
	}
	const own = "203.0.113.50"
	add := func(kind, network string, length time.Duration) string {
		t.Helper()
		id, err := r.orch.AddFuguNetwork(ctx, kind, network, length, own)
		if err != nil {
			t.Fatalf("%s %s: %v", kind, network, err)
		}
		return id
	}
	refused := func(kind, network string, length time.Duration, why string) {
		t.Helper()
		if _, err := r.orch.AddFuguNetwork(ctx, kind, network, length, own); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s %s = %v, want %q", kind, network, err, why)
		}
	}
	refused("ban", own, 0, "your own address")
	refused("ban", "::ffff:"+own, 0, "your own address")
	refused("ban", "203.0.113.0/24", 0, "your own address")
	refused("ban", "0.0.0.0/0", 0, "your own address")
	refused("ban", "10.0.0.0/24", time.Hour, "node alpha")
	refused("ban", "198.51.100.20", time.Hour, "node beta")
	refused("ban", "x", 0, "not an address")
	refused("ban", "::ffff:203.0.113.0/120", 0, "IPv4")
	refused("drop", "192.0.2.1", 0, "allow or ban")
	refused("ban", "192.0.2.1", time.Second, "1 minute")
	refused("ban", "192.0.2.1", FuguMaxBan+time.Minute, "30 days")
	refused("allow", "192.0.2.1", time.Hour, "")
	t.Setenv("TAKO_FUGU_TRUSTED_PROXIES", "192.0.2.128/25")
	refused("ban", "192.0.2.0/24", 0, "proxy")
	refused("ban", "192.0.2.129", 0, "proxy")
	t.Setenv("TAKO_FUGU_TRUSTED_PROXIES", "")

	// What is allowed may lie in a range that is banned, but not the other way round.
	add("allow", own, 0)
	refused("ban", own, 0, "is allowed")
	short := add("ban", "203.0.113.9/24", time.Hour)
	add("ban", "2001:db8::5", 0)
	add("ban", "192.0.2.1", time.Hour)
	last := add("ban", "192.0.2.1", 0) // the same again, now for good
	list, err := r.orch.FuguNetworks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range list {
		if n.Until != nil {
			n.Network += " ends"
		}
		got = append(got, n.Kind+" "+n.Network)
	}
	slices.Sort(got)
	if want := []string{"allow 203.0.113.50/32", "ban 192.0.2.1/32", "ban 2001:db8::/64", "ban 203.0.113.0/24 ends"}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}

	if err := r.orch.SyncAllFugu(ctx); err != nil {
		t.Fatal(err)
	}
	for _, node := range []string{"a", "b"} {
		r.settle(node)
		var p fuguPolicy
		if err := json.Unmarshal([]byte(r.policy(node)), &p); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(p.Allow, []string{"203.0.113.50/32"}) || len(p.Bans) != 3 {
			t.Fatalf("%s knows %+v", node, p)
		}
		for _, b := range p.Bans {
			left := time.Until(time.Unix(b.Until, 0))
			if ends := b.ID == short; ends != (b.Until != 0) || ends && (left < 59*time.Minute || left > 61*time.Minute) {
				t.Errorf("%s has %+v", node, b)
			}
		}
	}

	if kind, err := r.orch.RemoveFuguNetwork(ctx, last); kind != "ban" || err != nil {
		t.Error(kind, err)
	}
	if kind, err := r.orch.RemoveFuguNetwork(ctx, last); kind != "" || err != nil {
		t.Error("removed twice", kind, err)
	}
	r.exec(`UPDATE fugu_networks SET until = 1 WHERE id = '` + short + `'`)
	if err := r.orch.SyncAllFugu(ctx); err != nil {
		t.Fatal(err)
	}
	r.settle("a")
	if p := r.policy("a"); strings.Contains(p, short) || strings.Contains(p, last) || !strings.Contains(p, "2001:db8::/64") {
		t.Errorf("after the end of two: %s", p)
	}
}

func TestPathsAndUserAgentsOfAService(t *testing.T) {
	r := newFuguRig(t)
	r.install("a")
	r.set("block", func(s *FuguSettings) {
		s.BlockPaths, s.BlockAgents = []string{" /wp-admin ", "/.env"}, []string{"sqlmap "}
	})
	r.settle("a")
	if p := r.policy("a"); !strings.Contains(p, `"block_paths":["/wp-admin","/.env"],"block_agents":["sqlmap"]`) {
		t.Error(p)
	}
	for _, bad := range []string{"", "/", "//", "/..", "/a/../", "wp-admin", "/a/*", "/a?b", "/a#b", "/%2e", "/;a", `/\`} {
		if (&FuguSettings{Mode: "block", Profile: "standard", BlockPaths: []string{bad}}).Check() == nil {
			t.Errorf("path %q", bad)
		}
	}
	for _, bad := range []string{"", " ab "} {
		if (&FuguSettings{Mode: "block", Profile: "standard", BlockAgents: []string{bad}}).Check() == nil {
			t.Errorf("user agent %q", bad)
		}
	}
}

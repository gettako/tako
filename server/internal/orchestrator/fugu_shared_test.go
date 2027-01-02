package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// shareRig has shop and blog on node a, and docs, quiet, watched and never on node b. Only the first
// three ban addresses.
type shareRig struct {
	*proRig
	lines int
}

func newShareRig(t *testing.T) *shareRig {
	r := &shareRig{proRig: newProRig(t)}
	r.until = time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	carry := fuguCarryAfter
	t.Cleanup(func() { fuguCarryAfter = carry })
	fuguCarryAfter = 20 * time.Millisecond
	for _, s := range []struct{ node, slug, mode, ban string }{
		{"a", "shop", "block", "30m"}, {"a", "blog", "block", "4h"},
		{"b", "docs", "block", "30m"}, {"b", "watched", "monitor", "30m"}, {"b", "never", "block", ""},
	} {
		r.addService(s.node, s.slug)
		r.settings(s.slug, s.mode, s.ban)
	}
	r.exec(`UPDATE service_fugu SET bans_from = 1`)
	r.connect("b")
	r.fuguRig.install("a")
	r.fuguRig.install("b")
	r.proRig.install()
	return r
}

func (r *shareRig) settings(slug, mode, ban string) {
	r.t.Helper()
	if err := r.orch.SetFuguSettings(context.Background(), slug, FuguSettings{Mode: mode, Profile: "standard", Ban: ban}); err != nil {
		r.t.Fatal(err)
	}
}

func (r *shareRig) share(on bool, except ...string) {
	r.t.Helper()
	if err := r.orch.SetFuguSharing(context.Background(), FuguSharing{Enabled: on, Except: except}); err != nil {
		r.t.Fatal(err)
	}
	r.sync()
}

func (r *shareRig) sync() {
	r.t.Helper()
	if err := r.orch.SyncAllFugu(context.Background()); err != nil {
		r.t.Fatal(err)
	}
}

// bans reports what Fugu did, as the heartbeat of a node does.
func (r *shareRig) bans(node, slug, ip string, ago time.Duration) (id string) {
	r.t.Helper()
	r.lines++
	id = fmt.Sprintf("B%d", r.lines)
	line := fmt.Sprintf(`{"id":%q,"ts":%q,"action":"banned","service":%q,"client_ip":%q}`, id, time.Now().Add(-ago).UTC().Format(time.RFC3339Nano), slug, ip)
	if _, err := r.orch.Heartbeat(context.Background(), &takov1.HeartbeatRequest{NodeId: node, FuguStatus: "running", FuguLog: [][]byte{[]byte(line)}}); err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *shareRig) policies() map[string]fuguService {
	r.t.Helper()
	out := map[string]fuguService{}
	for _, node := range []string{"a", "b"} {
		var p fuguPolicy
		if err := json.Unmarshal([]byte(r.policy(node)), &p); err != nil {
			r.t.Fatal(err)
		}
		for slug, s := range p.Services {
			out[slug] = s
		}
	}
	return out
}

// refuse waits until exactly these services refuse the address.
func (r *shareRig) refuse(when, ip string, want ...string) {
	r.t.Helper()
	var got []string
	same := func() bool {
		got = nil
		for slug, s := range r.policies() {
			if slices.ContainsFunc(s.Bans, func(b fuguShutOut) bool { return b.Address == ip && b.Until > time.Now().Unix() }) {
				got = append(got, slug)
			}
		}
		slices.Sort(got)
		return slices.Equal(got, want)
	}
	// It also has to stay so once all that waits is sent.
	first := waitFor(same)
	time.Sleep(3 * fuguCarryAfter)
	r.settle("a")
	r.settle("b")
	if !first || !same() {
		r.t.Errorf("%s: %v refuse %s, want %v", when, got, ip, want)
	}
}

func TestABanOnTwoServicesIsShared(t *testing.T) {
	r := newShareRig(t)
	ctx := context.Background()
	const scanner = "203.0.113.7"

	r.bans("a", "shop", scanner, 10*time.Minute)
	second := r.bans("a", "blog", scanner, 5*time.Minute)
	r.refuse("switched off", scanner, "blog", "shop")
	r.share(true)
	r.refuse("switched on", scanner, "blog", "docs", "shop")

	shared, err := r.orch.SharedFuguBans(ctx)
	if err != nil || len(shared) != 1 {
		t.Fatal(shared, err)
	}
	if b := shared[0]; b.ID != second || b.Address != scanner || len(b.From) != 2 || b.From[0].Name != "shop" || b.From[1].Name != "blog" ||
		time.Until(b.Until).Round(time.Minute) != 235*time.Minute {
		t.Errorf("%+v", b)
	}
	// Each service shows it once, with the later end.
	for node, slug := range map[string]string{"a": "shop", "b": "docs"} {
		bans, err := r.orch.ServiceFuguBans(ctx, node, slug)
		if err != nil || len(bans) != 1 || len(bans[0].SharedFrom) != 2 || !bans[0].Until.Equal(shared[0].Until) {
			t.Errorf("%s: %+v %v", slug, bans, err)
		}
	}
	if bans, _ := r.orch.ServiceFuguBans(ctx, "b", "never"); len(bans) != 0 {
		t.Errorf("a service that never bans refuses %+v", bans)
	}

	// On one service alone, also twice there, or one after the other.
	r.bans("a", "shop", "203.0.113.8", 29*time.Minute)
	r.bans("a", "shop", "203.0.113.8", time.Minute)
	r.bans("a", "shop", "203.0.113.9", 50*time.Minute)
	r.bans("a", "blog", "203.0.113.9", 10*time.Minute)
	r.refuse("one service", "203.0.113.8", "shop")
	r.refuse("one after the other", "203.0.113.9", "blog")

	// Across the nodes, with a whole /64, and without anybody doing something.
	r.bans("a", "shop", "2001:db8::1", time.Minute)
	r.bans("b", "docs", "2001:db8::2", time.Second)
	r.refuse("across nodes", "2001:db8::", "blog", "docs", "shop")
}

func TestOneLiftEndsASharedBanEverywhere(t *testing.T) {
	r := newShareRig(t)
	ctx := context.Background()
	r.share(true)
	for name, lift := range map[string]func(first, second string) (bool, error){
		"from the list of all":             func(_, second string) (bool, error) { return r.orch.LiftSharedFuguBan(ctx, second) },
		"from a service that got it":       func(_, second string) (bool, error) { return r.orch.LiftFuguBan(ctx, "docs", second) },
		"from a service that it came from": func(first, _ string) (bool, error) { return r.orch.LiftFuguBan(ctx, "shop", first) },
	} {
		ip := fmt.Sprintf("203.0.113.%d", 10+r.lines)
		first, second := r.bans("a", "shop", ip, 2*time.Minute), r.bans("a", "blog", ip, time.Minute)
		if _, err := r.orch.BanFuguAddress(ctx, "b", "docs", netip.MustParseAddr(ip), time.Hour); err != nil {
			t.Fatal(err)
		}
		r.refuse(name+", before", ip, "blog", "docs", "shop")
		if ok, err := lift(first, second); !ok || err != nil {
			t.Fatal(name, ok, err)
		}
		r.sync()
		r.refuse(name, ip)
		p := r.policies()
		if !slices.Contains(p["shop"].Lifted, first) || !slices.Contains(p["blog"].Lifted, second) {
			t.Errorf("%s: Fugu still has the bans it began: %v %v", name, p["shop"].Lifted, p["blog"].Lifted)
		}
		if ok, err := lift(first, second); ok || err != nil {
			t.Errorf("%s: lifted twice, %v", name, err)
		}
		// One new ban does not bring it back, and two do.
		r.bans("a", "blog", ip, 0)
		r.refuse(name+", banned once more", ip, "blog")
		r.bans("b", "docs", ip, 0)
		r.refuse(name+", banned twice more", ip, "blog", "docs", "shop")
	}
	// A service that takes no part lifts only its own.
	ip := "203.0.113.200"
	r.bans("a", "shop", ip, time.Minute)
	r.bans("a", "blog", ip, time.Minute)
	id, err := r.orch.BanFuguAddress(ctx, "b", "never", netip.MustParseAddr(ip), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := r.orch.LiftFuguBan(ctx, "never", id); !ok || err != nil {
		t.Fatal(ok, err)
	}
	r.sync()
	r.refuse("lifted where nothing is shared", ip, "blog", "docs", "shop")
}

func TestAddressesThatAreNeverShared(t *testing.T) {
	r := newShareRig(t)
	r.exec(`UPDATE nodes SET public_ip = '198.51.100.200' WHERE id = 'b'`)
	t.Setenv("TAKO_FUGU_TRUSTED_PROXIES", "192.0.2.0/24,2001:db8:5::7")
	r.share(true, "198.51.100.7", "2001:db8:1::/48")
	for why, ip := range map[string]string{
		"Cloudflare, though the switch is off": "104.16.1.1",
		"Cloudflare over IPv6":                 "2606:4700::1",
		"a trusted proxy":                      "192.0.2.9",
		"one address of a /64":                 "2001:db8:5::7",
		"left out":                             "198.51.100.7",
		"left out with its network":            "2001:db8:1:2::3",
		"a node":                               "198.51.100.200",
		"private":                              "172.18.0.1",
		"behind the NAT of a carrier":          "100.64.0.9",
	} {
		r.bans("a", "shop", ip, time.Minute)
		r.bans("a", "blog", ip, time.Minute)
		r.refuse(why, fuguFrom(netip.MustParseAddr(ip)).Addr().String(), "blog", "shop")
	}
	if shared, err := r.orch.SharedFuguBans(context.Background()); err != nil || len(shared) != 0 {
		t.Errorf("%+v %v", shared, err)
	}
	for _, bad := range []string{"office", "", "203.0.113.0/33"} {
		if err := r.orch.SetFuguSharing(context.Background(), FuguSharing{Except: []string{bad}}); err == nil {
			t.Errorf("took %q", bad)
		}
	}
}

func TestSharingEndsWithTheLicenseAndTheSwitch(t *testing.T) {
	r := newShareRig(t)
	ctx := context.Background()
	const scanner = "203.0.113.7"
	r.share(true)
	r.bans("a", "shop", scanner, time.Minute)
	r.bans("a", "blog", scanner, time.Minute)
	r.refuse("with a license", scanner, "blog", "docs", "shop")

	// Tako Pro is down, and the license still counts.
	r.mu.Lock()
	r.down = true
	r.mu.Unlock()
	r.orch.tickTakoPro(ctx)
	r.sync()
	r.refuse("without Tako Pro", scanner, "blog", "docs", "shop")

	r.exec(`UPDATE cluster_settings SET value = '1' WHERE key = 'tako_pro_until'`)
	r.orch.tickTakoPro(ctx)
	r.refuse("after the license", scanner, "blog", "shop")
	r.bans("a", "shop", "203.0.113.8", time.Minute)
	r.bans("a", "blog", "203.0.113.8", time.Minute)
	r.refuse("a new one after the license", "203.0.113.8", "blog", "shop")
	if s, err := r.orch.FuguSharing(ctx); err != nil || !s.Enabled {
		t.Errorf("the choice went with the license: %+v %v", s, err)
	}
	if err := r.orch.SetFuguSharing(ctx, FuguSharing{Enabled: true}); err == nil || !strings.Contains(err.Error(), "license") {
		t.Error("switched on without a license:", err)
	}

	// A renewal brings it back, and the switch ends it.
	r.mu.Lock()
	r.down = false
	r.mu.Unlock()
	r.orch.tickTakoPro(ctx)
	r.refuse("after the renewal", scanner, "blog", "docs", "shop")
	r.share(false)
	r.refuse("switched off", scanner, "blog", "shop")
}

func TestASettingEndsWhatCameFromIt(t *testing.T) {
	r := newShareRig(t)
	const scanner = "203.0.113.7"
	r.share(true)
	r.bans("a", "shop", scanner, time.Minute)
	r.bans("a", "blog", scanner, time.Minute)
	r.refuse("before", scanner, "blog", "docs", "shop")
	r.settings("shop", "block", "4h")
	r.sync()
	r.refuse("after another length", scanner, "blog")
}

// An agent from before Fugu refuses every policy, and a node can be offline. Neither holds up the rest.
func TestANodeThatCannotTakeASharedBan(t *testing.T) {
	r := newShareRig(t)
	const scanner = "203.0.113.7"
	r.share(true)
	before := r.moveRig.fugu
	r.moveRig.fugu = func(node, action string) (string, bool) {
		if node == "b" {
			return "unsupported action", false
		}
		return before(node, action)
	}
	r.bans("b", "docs", scanner, time.Minute)
	r.bans("a", "shop", scanner, time.Minute)
	r.refuse("the other node", scanner, "blog", "shop")
	if n := r.settle("b"); !strings.Contains(n.Error, "too old") {
		t.Errorf("%+v", n)
	}
}

func TestHowLongASharedBanGoesOn(t *testing.T) {
	at := func(hours float64) time.Time { return time.Unix(0, 0).Add(time.Duration(hours * float64(time.Hour))) }
	ban := func(service string, since, until float64) fuguOwnBan {
		return fuguOwnBan{id: service, service: service, since: at(since), until: at(until), end: at(until)}
	}
	lifted := func(b fuguOwnBan, when float64) fuguOwnBan { b.lifted, b.end = true, at(when); return b }
	for why, c := range map[string]struct {
		bans []fuguOwnBan
		want string
	}{
		"the later end":              {[]fuguOwnBan{ban("a", 0, 1), ban("b", 0.5, 1.5)}, "b 0.5-1.5"},
		"the first lasts longer":     {[]fuguOwnBan{ban("a", 0, 4), ban("b", 1, 1.5)}, "b 1-4"},
		"a day at most":              {[]fuguOwnBan{ban("a", 0, 900), ban("b", 1, 900)}, "b 1-25"},
		"no time in common":          {[]fuguOwnBan{ban("a", 0, 1), ban("b", 1, 2)}, ""},
		"one of two is lifted":       {[]fuguOwnBan{lifted(ban("a", 0, 4), 2), ban("b", 1, 4)}, "b 1-2"},
		"one of three is lifted":     {[]fuguOwnBan{lifted(ban("a", 0, 4), 2), ban("b", 1, 4), ban("c", 1.5, 3)}, "b 1-4"},
		"lifted before the next one": {[]fuguOwnBan{lifted(ban("a", 0, 4), 1), ban("b", 2, 4)}, ""},
		"twice":                      {[]fuguOwnBan{ban("a", 0, 1), ban("b", 0, 1), ban("a", 5, 6), ban("b", 5, 6)}, "b 0-1, b 5-6"},
	} {
		got := []string{}
		for _, s := range shareFuguBans(c.bans) {
			got = append(got, fmt.Sprintf("%s %v-%v", s.ID, s.Since.Sub(at(0)).Hours(), s.Until.Sub(at(0)).Hours()))
		}
		if strings.Join(got, ", ") != c.want {
			t.Errorf("%s: %v, want %s", why, got, c.want)
		}
	}
}

func TestSharedBansLeaveRoomForOwnBans(t *testing.T) {
	r := newShareRig(t)
	const addresses = 2600 // for two services of node a, so more than both limits
	now := time.Now().UnixMilli()
	r.exec(fmt.Sprintf(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < %d)
		INSERT INTO fugu_bans (id, service_id, address, since, until)
		SELECT s.value || i, s.value, '20.0.' || (i / 256) || '.' || (i %% 256) || '/32', %d, %d
		FROM n, json_each('["shop", "blog"]') s`, addresses, now-1000, now+600_000))
	r.share(false)
	r.settle("a")
	own := r.policies()
	r.share(true)
	r.settle("a")
	r.settle("b")
	got := r.policies()
	if n := len(got["docs"].Bans); n != addresses {
		t.Errorf("the other node got %d", n)
	}
	ownCount, count := len(own["shop"].Bans)+len(own["blog"].Bans), len(got["shop"].Bans)+len(got["blog"].Bans)
	if ownCount == 0 || count-ownCount != fuguMaxShared {
		t.Errorf("%d bans of its own and %d with the shared ones", ownCount, count)
	}
}

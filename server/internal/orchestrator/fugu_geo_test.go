package orchestrator

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"

	"gettako.dev/tako/internal/geoip"
)

func geoReader(t *testing.T, networks map[string]mmdbtype.Map) *geoip.Reader {
	t.Helper()
	w, err := mmdbwriter.New(mmdbwriter.Options{DatabaseType: "Test", RecordSize: 24, IncludeReservedNetworks: true})
	if err != nil {
		t.Fatal(err)
	}
	for cidr, record := range networks {
		_, n, _ := net.ParseCIDR(cidr)
		if err := w.Insert(n, record); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "test.mmdb")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteTo(f); err != nil {
		t.Fatal(err)
	}
	f.Close()
	r, err := geoip.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

func newGeoRig(t *testing.T) *proRig {
	r := newProRig(t)
	country := func(code string) mmdbtype.Map {
		return mmdbtype.Map{"country": mmdbtype.Map{"iso_code": mmdbtype.String(code)}}
	}
	r.orch.SetFuguGeo(
		geoReader(t, map[string]mmdbtype.Map{"103.10.0.0/16": country("ID"), "8.8.8.0/24": country("US")}),
		geoReader(t, map[string]mmdbtype.Map{"8.8.8.0/24": {"autonomous_system_number": mmdbtype.Uint32(15169)}}),
	)
	r.until = time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	r.set("block", nil)

	r.fuguRig.install("a")
	r.settle("a")
	return r
}

func geoRule(is string, not bool, value string) FuguRuleChange {
	rule := fuguTestRule("Places", "deny", FuguCondition{Field: "ip", Is: is, Not: not, Value: value})
	rule.ServiceID = "s"
	return rule
}

func (r *proRig) rules() (p fuguPolicy) {
	r.t.Helper()
	r.settle("a")
	if err := json.Unmarshal([]byte(r.policy("a")), &p); err != nil {
		r.t.Fatal(err)
	}
	return p
}

func TestRulesOnCountriesNeedALicence(t *testing.T) {
	r := newGeoRig(t)
	ctx := context.Background()
	save := func(rule FuguRuleChange, own string) (string, error) {
		id, _, err := r.orch.SaveFuguRule(ctx, rule, own)
		return id, err
	}
	if _, err := save(geoRule("country", false, "US"), ""); err == nil || !strings.Contains(err.Error(), "licence") {
		t.Fatal("without a licence:", err)
	}
	r.install()

	rule := geoRule("country", true, " id ,ID")
	rule.Any = append(rule.Any, []FuguCondition{{Field: "path", Is: "below", Value: "/wp-admin"}})
	if _, err := save(rule, "8.8.8.8"); err == nil || !strings.Contains(err.Error(), "your own address") {
		t.Error("shuts out who saves it:", err)
	}
	// Nobody knows where these are from.
	for _, own := range []string{"10.0.0.7", "198.51.100.1", "103.10.0.1"} {
		if _, err := save(rule, own); err != nil {
			t.Fatal(own, err)
		}
	}
	r.exec(`DELETE FROM fugu_rules`)
	id, err := save(rule, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.orch.SyncAllFugu(ctx); err != nil {
		t.Fatal(err)
	}
	p := r.rules()
	if len(p.Rules) != 1 || len(p.Rules[0].Any) != 2 {
		t.Fatalf("%+v", p.Rules)
	}
	if got := p.Rules[0].Any[0][0]; got.Is != "list" || !got.Not || !slices.Equal(got.Values, []string{"country:ID", "country:"}) || len(p.Lists) != 2 || p.Lists["country:ID"] == "" {
		t.Errorf("%+v, %+v", got, p.Lists)
	}

	idle := func() string {
		t.Helper()
		rules, err := r.orch.FuguRules(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.orch.DescribeFuguRules(ctx, rules); err != nil {
			t.Fatal(err)
		}
		return rules[0].Idle
	}
	// Tako Pro is down, and Tako starts again.
	r.mu.Lock()
	r.down = true
	r.mu.Unlock()
	r.orch.takoPro.ruled = nil
	r.orch.tickTakoPro(ctx)
	if p := r.rules(); len(p.Rules[0].Any) != 2 {
		t.Errorf("a rule went with Tako Pro: %+v", p.Rules)
	}
	// The licence ends while it is down. What is free goes on.
	r.exec(`UPDATE cluster_settings SET value = '1' WHERE key = 'tako_pro_until'`)
	r.orch.tickTakoPro(ctx)
	if p := r.rules(); len(p.Rules) != 1 || len(p.Rules[0].Any) != 1 || p.Rules[0].Any[0][0].Field != "path" || p.Lists != nil {
		t.Errorf("after the licence: %+v, %+v", p.Rules, p.Lists)
	}
	if got := idle(); got != "" {
		t.Error("one group still counts:", got)
	}
	// It can be switched off, and not on again.
	rule.ID, rule.Enabled, rule.Any = id, false, rule.Any[:1]
	if _, err := save(rule, ""); err != nil {
		t.Error(err)
	}
	rule.Enabled = true
	if _, err := save(rule, ""); err == nil {
		t.Error("switched on without a licence")
	}
	r.exec(`UPDATE fugu_rules SET enabled = 1`)
	if got := idle(); !strings.Contains(got, "licence") {
		t.Error(got)
	}
	r.exec(`DELETE FROM service_fugu`)

	// A renewal brings it back.
	r.mu.Lock()
	r.down = false
	r.mu.Unlock()
	r.set("block", nil)
	r.orch.tickTakoPro(ctx)
	if p := r.rules(); len(p.Rules) != 1 || len(p.Lists) != 2 {
		t.Errorf("after the renewal: %+v", p)
	}
	if err := r.orch.RemoveTakoPro(ctx, false); err != nil {
		t.Fatal(err)
	}
	if p := r.rules(); len(p.Rules) != 0 {
		t.Errorf("without Tako Pro: %+v", p.Rules)
	}
}

func TestMistakesInRulesOnCountries(t *testing.T) {
	r := newGeoRig(t)
	r.install()
	allow, all := geoRule("country", false, "ID"), geoRule("country", false, "ID")
	allow.Action, all.ServiceID = "allow", ""
	for why, rule := range map[string]FuguRuleChange{
		"deny": allow, "one service": all,
		"must look like ID":      geoRule("country", false, "Indonesia"),
		"must look like AS64500": geoRule("asn", false, "Telkom"),
		"no address of FR":       geoRule("country", false, "ID,FR"),
		"no address of 7713":     geoRule("asn", false, "AS7713"),
	} {
		if _, _, err := r.orch.SaveFuguRule(context.Background(), rule, ""); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", why, err)
		}
	}
	if _, _, err := r.orch.SaveFuguRule(context.Background(), geoRule("asn", false, "as15169"), ""); err != nil {
		t.Error(err)
	}
	// An update brought an image without the database.
	r.orch.SetFuguGeo(nil, nil)
	if err := r.orch.SyncAllFugu(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p := r.rules(); len(p.Rules) != 0 {
		t.Errorf("%+v", p.Rules)
	}
}

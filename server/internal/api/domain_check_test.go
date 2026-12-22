package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"testing"
	"time"
)

type domainRig struct{ *alertRig }

func (r domainRig) stored() (string, map[string]any) {
	r.t.Helper()
	row, err := r.orch.Queries().GetSetting(context.Background(), "domain_settings")
	if err != nil {
		r.t.Fatal(err)
	}
	var settings map[string]any
	if err := json.Unmarshal([]byte(row.Value), &settings); err != nil {
		r.t.Fatal(err)
	}
	return row.Value, settings
}

func (r domainRig) save(value string) {
	r.t.Helper()
	if rec := r.request(http.MethodPut, "/settings/domain_settings", `{"value":`+value+`}`); rec.Code != http.StatusOK {
		r.t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
}

func (r domainRig) check(now time.Time) {
	r.t.Helper()
	if err := recordConsoleDomain(context.Background(), r.orch, now); err != nil {
		r.t.Fatal(err)
	}
}

// lookups replaces DNS and returns how often it was asked.
func (r domainRig) lookups(answer func()) *int {
	previous, asked := lookupDomainIPs, 0
	lookupDomainIPs = func(context.Context, string) ([]net.IP, error) {
		asked++
		answer()
		return []net.IP{net.ParseIP("203.0.113.9")}, nil
	}
	r.t.Cleanup(func() { lookupDomainIPs = previous })
	return &asked
}

// #359: checking a domain, also the saved one, changes nothing.
func TestVerifyingADomainSavesNothing(t *testing.T) {
	rig := domainRig{newAlertRig(t)}
	rig.save(`{"domain":"console.example.com","cloudflareApiToken":"cf-token","sslActive":true,"sslStatus":"active","sslIssuer":"R11"}`)
	before, _ := rig.stored()
	rig.lookups(func() {})
	for _, domain := range []string{"other.example.com", "console.example.com", "127-0-0-1.sslip.io"} {
		if rec := rig.request(http.MethodPost, "/settings/domain/verify", `{"domain":"`+domain+`","expectedIp":"127.0.0.1"}`); rec.Code != http.StatusOK {
			t.Fatalf("verify = %d %s", rec.Code, rec.Body)
		}
		if after, _ := rig.stored(); after != before {
			t.Errorf("verifying %s changed the settings\nfrom %s\nto   %s", domain, before, after)
		}
	}
}

// #359: the state of the saved domain is recorded without the save waiting for DNS, and kept fresh.
func TestTheSavedDomainIsChecked(t *testing.T) {
	rig := domainRig{newAlertRig(t)}
	now := time.Now().UTC()
	rig.check(now) // nothing saved yet

	asked := rig.lookups(func() {})
	rig.save(`{"domain":"console.example.com","customDnsIp":"203.0.113.7","cloudflareApiToken":"cf-token","lastCheckedAt":"2999-01-01T00:00:00Z"}`)
	if *asked != 0 {
		t.Fatal("the save waited for DNS")
	}
	rig.check(now)
	if _, s := rig.stored(); s["dnsVerified"] != false || s["sslStatus"] != "pending_dns" || s["lastCheckedAt"] == nil {
		t.Fatalf("after the check: %v", s)
	}
	rig.check(now.Add(time.Minute))
	if *asked != 1 {
		t.Fatalf("DNS was asked %d times within a minute", *asked)
	}

	// Another expected address is checked again, and what is no longer true goes away.
	rig.save(`{"customDnsIp":"203.0.113.9","sslIssuer":"R11"}`)
	previous := lookupDomainIPs
	rig.check(now.Add(time.Minute))
	if _, s := rig.stored(); *asked != 2 || s["dnsVerified"] != true || s["domain"] != "console.example.com" || s["cloudflareApiToken"] == nil {
		t.Fatalf("after the second save: %v", s)
	}
	lookupDomainIPs = func(context.Context, string) ([]net.IP, error) { return nil, nil }
	rig.check(now.Add(10 * time.Minute))
	lookupDomainIPs = previous
	if _, s := rig.stored(); s["dnsVerified"] != false || s["sslIssuer"] != nil {
		t.Fatalf("a removed record still counts: %v", s)
	}
}

// #359: a save during the check is not undone by its result.
func TestASaveDuringTheDomainCheckWins(t *testing.T) {
	rig := domainRig{newAlertRig(t)}
	rig.save(`{"domain":"one.example.com"}`)
	rig.lookups(func() { rig.save(`{"domain":"two.example.com"}`) })
	rig.check(time.Now())
	if _, s := rig.stored(); s["domain"] != "two.example.com" || s["lastCheckedAt"] != nil {
		t.Fatalf("stored %v", s)
	}
}

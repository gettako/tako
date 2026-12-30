package api

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

func TestDomainThatStopsPointingAtItsNodeIsReported(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`UPDATE nodes SET public_ip = '203.0.113.5'`)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES ('s', 'p', 'n1', 'shop', 'shop', 'maintenance')`)
	for _, d := range []string{"shop.test", "never.test", "shop-203-0-113-5.sslip.io", "*.shop.test"} {
		rig.exec(`INSERT INTO service_domains (id, service_id, domain, ssl, port, path) VALUES (?, 's', ?, 1, 80, '/')`, d, d)
	}
	answer, failure := map[string][]string{}, error(nil)
	previous := lookupDomainIPs
	t.Cleanup(func() { lookupDomainIPs = previous })
	lookupDomainIPs = func(_ context.Context, host string) (ips []net.IP, err error) {
		if failure != nil {
			return nil, failure
		}
		for _, text := range answer[host] {
			ips = append(ips, net.ParseIP(text))
		}
		if ips == nil {
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		}
		return ips, nil
	}
	// As the two watchers do: a lookup every 5 minutes, the rules every minute.
	run := func(minutes int) (got []string) {
		t.Helper()
		for range minutes / 5 {
			if err := checkDomainsDNS(t.Context(), rig.orch, rig.now); err != nil {
				t.Fatal(err)
			}
			got = append(got, rig.run(5)...)
		}
		return got
	}

	answer["shop.test"], answer["never.test"] = []string{"203.0.113.5"}, []string{"198.51.100.1"}
	rig.expect(run(60)) // right, and never right

	answer["shop.test"] = []string{"198.51.100.9", "198.51.100.8"}
	began := rig.now.Format("2006-01-02 15:04 UTC")
	rig.expect(run(10)) // too short
	got := run(120)
	rig.expect(got, "Domain shop.test no longer points to node alpha")
	for _, part := range []string{"Service: shop", "It points to 198.51.100.8, 198.51.100.9, but the node has 203.0.113.5", "Since " + began} {
		if !strings.Contains(got[0], part) {
			t.Errorf("%q is missing in %q", part, got[0])
		}
	}

	// A resolver that fails says nothing about the domain.
	failure = errors.New("server misbehaving")
	rig.expect(run(30))
	failure = nil
	answer["shop.test"] = []string{"203.0.113.5"}
	rig.expect(run(30), "Domain shop.test points to node alpha again")

	// The proxy of Cloudflare hides the node.
	answer["shop.test"] = []string{"104.16.1.2", "2606:4700::1"}
	rig.expect(run(60))
	delete(answer, "shop.test")
	got = run(90)
	rig.expect(got, "Domain shop.test no longer points")
	if !strings.Contains(got[0], "It has no DNS record") {
		t.Errorf("message = %q", got[0])
	}

	// Removed from the service: nothing to report, not even that it is over.
	rig.exec(`DELETE FROM service_domains WHERE domain = 'shop.test'`)
	rig.expect(run(30))
	var left int
	if err := rig.orch.DB().QueryRow(`SELECT COUNT(*) FROM domain_dns`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d domains left, %v", left, err)
	}
}

func TestStoppedServiceSendsNoDNSAlert(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES ('s', 'p', 'n1', 'shop', 'shop', 'stopped')`)
	rig.exec(`INSERT INTO service_domains (id, service_id, domain, ssl, port, path) VALUES ('d', 's', 'shop.test', 1, 80, '/')`)
	rig.exec(`INSERT INTO domain_dns (domain, service_id, problem, since) VALUES ('shop.test', 's', 'It has no DNS record', ?)`, time.Now().UTC().Format(time.RFC3339))
	rig.expect(rig.run(60))
}

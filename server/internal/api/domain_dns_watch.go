package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"gettako.dev/tako/internal/orchestrator"
)

// cloudflareRanges are from https://www.cloudflare.com/ips/. The DNS of a domain behind its proxy
// says nothing about the node. After a change here, the console offers to bring it to the nodes.
var cloudflareRanges = func() (out []netip.Prefix) {
	for text := range strings.FieldsSeq(`
		173.245.48.0/20 103.21.244.0/22 103.22.200.0/22 103.31.4.0/22 141.101.64.0/18 108.162.192.0/18
		190.93.240.0/20 188.114.96.0/20 197.234.240.0/22 198.41.128.0/17 162.158.0.0/15 104.16.0.0/13
		104.24.0.0/14 172.64.0.0/13 131.0.72.0/22
		2400:cb00::/32 2606:4700::/32 2803:f800::/32 2405:b500::/32 2405:8100::/32 2a06:98c0::/29 2c0f:f248::/32`) {
		out = append(out, netip.MustParsePrefix(text))
	}
	return out
}()

func cloudflareNetworks() []string {
	out := make([]string, len(cloudflareRanges))
	for i, p := range cloudflareRanges {
		out[i] = p.String()
	}
	return out
}

func isCloudflare(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	return ok && slices.ContainsFunc(cloudflareRanges, func(p netip.Prefix) bool { return p.Contains(addr.Unmap()) })
}

// watchedDomain is a domain that pointed at the node of its service once, or may do so now.
type watchedDomain struct {
	domain, serviceID, service, node, nodeIP string
	// seen says that it pointed at the node. One that never did is not broken but not set up yet, or
	// reaches the node in a way that Tako does not know, such as a load balancer.
	seen           bool
	problem, since string
}

func watchedDomains(ctx context.Context, orch *orchestrator.Orchestrator) ([]watchedDomain, error) {
	rows, err := orch.DB().QueryContext(ctx, `
		SELECT DISTINCT d.domain, s.id, s.name, n.name, COALESCE(NULLIF(TRIM(n.public_ip), ''), TRIM(n.ip_address)),
			w.domain IS NOT NULL, COALESCE(w.problem, ''), COALESCE(w.since, '')
		FROM service_domains d
		JOIN services s ON s.id = d.service_id
		JOIN nodes n ON n.id = s.node_id
		LEFT JOIN domain_dns w ON w.domain = d.domain AND w.service_id = d.service_id
		WHERE s.status != 'stopped'
		ORDER BY d.domain, s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []watchedDomain
	for rows.Next() {
		var d watchedDomain
		if err := rows.Scan(&d.domain, &d.serviceID, &d.service, &d.node, &d.nodeIP, &d.seen, &d.problem, &d.since); err != nil {
			return nil, err
		}
		if d.nodeIP == "" || orchestrator.IsWildcardDNSHost(d.domain) || strings.HasPrefix(d.domain, "*.") {
			continue
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// StartDomainDNSWatcher looks up regularly whether the domains still point at their nodes.
func StartDomainDNSWatcher(ctx context.Context, orch *orchestrator.Orchestrator, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				if err := checkDomainsDNS(ctx, orch, now); err != nil {
					log.Printf("[tako-server] check the DNS of the domains: %v", err)
				}
			}
		}
	}()
}

func checkDomainsDNS(ctx context.Context, orch *orchestrator.Orchestrator, now time.Time) error {
	// A domain that comes back to a service starts anew.
	if _, err := orch.DB().ExecContext(ctx, `DELETE FROM domain_dns WHERE NOT EXISTS (
		SELECT 1 FROM service_domains d WHERE d.domain = domain_dns.domain AND d.service_id = domain_dns.service_id)`); err != nil {
		return err
	}
	domains, err := watchedDomains(ctx, orch)
	if err != nil {
		return err
	}
	for _, d := range domains {
		here, problem, ok := lookupProblem(ctx, d.domain, d.nodeIP)
		if !ok || (!d.seen && !here) || (d.seen && problem == d.problem) {
			continue
		}
		since := d.since
		if problem == "" {
			since = ""
		} else if since == "" {
			since = now.UTC().Format(time.RFC3339)
		}
		if _, err := orch.DB().ExecContext(ctx, `
			INSERT INTO domain_dns (domain, service_id, problem, since) VALUES (?, ?, ?, ?)
			ON CONFLICT(domain, service_id) DO UPDATE SET problem = excluded.problem, since = excluded.since`,
			d.domain, d.serviceID, problem, since); err != nil {
			return err
		}
	}
	return nil
}

// lookupProblem says whether a domain points at the node, or else what is wrong. ok is false when
// the lookup itself failed, which says nothing about the domain.
func lookupProblem(ctx context.Context, domain, nodeIP string) (here bool, problem string, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ips, err := lookupDomainIPs(ctx, domain)
	var dnsErr *net.DNSError
	if err != nil && (!errors.As(err, &dnsErr) || !dnsErr.IsNotFound) {
		return false, "", false
	}
	if len(ips) == 0 {
		return false, "It has no DNS record", true
	}
	var found []string
	for _, ip := range ips {
		if ip.String() == nodeIP {
			return true, "", true
		}
		found = append(found, ip.String())
	}
	if slices.ContainsFunc(ips, isCloudflare) {
		return false, "", true
	}
	slices.Sort(found) // DNS servers rotate them
	return false, "It points to " + strings.Join(found, ", "), true
}

// domainDNSSamples are the readings for the alert rule.
func domainDNSSamples(ctx context.Context, orch *orchestrator.Orchestrator) ([]alertSample, error) {
	domains, err := watchedDomains(ctx, orch)
	if err != nil {
		return nil, err
	}
	var out []alertSample
	for _, d := range domains {
		if !d.seen {
			continue
		}
		since := d.since
		if at, err := time.Parse(time.RFC3339, since); err == nil {
			since = at.Format("2006-01-02 15:04 UTC")
		}
		out = append(out, alertSample{
			rule: ruleDomainDNS, target: d.serviceID + " " + d.domain, name: d.domain, bad: d.problem != "",
			fired:     fmt.Sprintf("Domain %s no longer points to node %s", d.domain, d.node),
			recovered: fmt.Sprintf("Domain %s points to node %s again", d.domain, d.node),
			detail: fmt.Sprintf("Service: %s\n%s, but the node has %s. Since %s.\nCheck the record at your DNS provider. Until it is right, visitors do not reach the service and its certificate cannot renew.",
				d.service, d.problem, d.nodeIP, since),
		})
	}
	return out, nil
}

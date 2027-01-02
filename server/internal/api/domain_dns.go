package api

import (
	"context"
	"strings"
	"time"
)

// DomainDNS reports where a domain's DNS points compared with the node serving it.
// It is information only: adding a domain is never blocked on it.
type DomainDNS struct {
	// Status is "resolves_here", "resolves_elsewhere" or "unresolved".
	Status      string   `json:"status"`
	ResolvedIPs []string `json:"resolvedIps"`
	// Record is the A record to create, empty when the node address is unknown.
	Record string `json:"record,omitempty"`
	// Cloudflare says that it points to the proxy of Cloudflare.
	Cloudflare bool `json:"cloudflare,omitempty"`
}

// checkDomainDNS resolves domain and compares the answer with the node's address.
func checkDomainDNS(ctx context.Context, domain, nodeIP string) DomainDNS {
	host := strings.TrimPrefix(domain, "*.")
	out := DomainDNS{Status: "unresolved", ResolvedIPs: []string{}}
	if nodeIP != "" {
		out.Record = "A " + domain + " " + nodeIP
	}

	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ips, err := lookupDomainIPs(lookupCtx, host)
	if err != nil || len(ips) == 0 {
		return out
	}
	out.Status = "resolves_elsewhere"
	for _, ip := range ips {
		s := ip.String()
		out.ResolvedIPs = append(out.ResolvedIPs, s)
		out.Cloudflare = out.Cloudflare || isCloudflare(ip)
		if s == nodeIP {
			out.Status = "resolves_here"
		}
	}
	return out
}

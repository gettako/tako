package api

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
)

// defaultTrustedProxies are the networks a reverse proxy (Traefik in docker,
// Incus, a LAN load balancer) normally connects from.
var defaultTrustedProxies = []string{"127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"}

var trustedProxies atomic.Pointer[[]netip.Prefix]

func init() { _ = ConfigureTrustedProxies("") }

// ConfigureTrustedProxies sets which peers may supply X-Forwarded-For and
// X-Real-IP. csv is a comma separated list of CIDRs or single IPs
// (TAKO_TRUSTED_PROXIES); empty restores the defaults. On error nothing changes.
func ConfigureTrustedProxies(csv string) error {
	entries := defaultTrustedProxies
	if strings.TrimSpace(csv) != "" {
		entries = strings.Split(csv, ",")
	}
	prefixes := make([]netip.Prefix, 0, len(entries))
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if p, err := netip.ParsePrefix(e); err == nil {
			prefixes = append(prefixes, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(e)
		if err != nil {
			return fmt.Errorf("invalid trusted proxy %q: want CIDR or IP", e)
		}
		prefixes = append(prefixes, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
	}
	trustedProxies.Store(&prefixes)
	return nil
}

func isTrustedProxy(a netip.Addr) bool {
	ps := trustedProxies.Load()
	if ps == nil {
		return false
	}
	a = a.Unmap()
	for _, p := range *ps {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func parseAddr(s string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	return a, err == nil
}

// extractRequestIP returns the client IP. Forwarding headers are honoured only
// when the TCP peer is a trusted proxy; the XFF chain is read from the right and
// the first untrusted hop is the client, so a client cannot choose its own IP.
func extractRequestIP(r *http.Request) string {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = h
	}
	peer, ok := parseAddr(host)
	if !ok {
		if host == "" {
			return "127.0.0.1"
		}
		return host
	}
	if !isTrustedProxy(peer) {
		return peer.String()
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		var leftmost string
		for i := len(parts) - 1; i >= 0; i-- {
			a, ok := parseAddr(parts[i])
			if !ok {
				continue
			}
			leftmost = a.String()
			if !isTrustedProxy(a) {
				return a.String()
			}
		}
		if leftmost != "" {
			return leftmost
		}
	}
	if a, ok := parseAddr(r.Header.Get("X-Real-IP")); ok {
		return a.String()
	}
	return peer.String()
}

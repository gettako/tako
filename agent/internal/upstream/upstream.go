// Package upstream checks the address of a service that runs outside Tako.
package upstream

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

// ActionPrefix comes before the address in the request of the server.
const ActionPrefix = "check-upstream:"

// Result says what this node found. Both are empty when the address may be used and answers.
type Result struct {
	// Refused is why no route may lead there.
	Refused string `json:"refused,omitempty"`
	// Down is why it does not serve visitors now.
	Down string `json:"down,omitempty"`
}

const timeout = 8 * time.Second

// Check looks the address up as Traefik on this node would, and asks it for its first page.
func Check(ctx context.Context, address string) Result {
	return check(ctx, address, nodeNetworks)
}

func check(ctx context.Context, address string, own func() ([]netip.Prefix, error)) Result {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" {
		return Result{Refused: "this is not an address"}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	if err != nil {
		return Result{Down: "The DNS does not know " + u.Hostname()}
	}
	networks, err := own()
	if err != nil {
		return Result{Refused: "the networks of this node are unknown: " + err.Error()}
	}
	for _, ip := range ips {
		if why := refused(ip.Unmap(), networks); why != "" {
			return Result{Refused: fmt.Sprintf("%s is %s", ip.Unmap(), why)}
		}
	}

	// To the address that was checked, whatever the DNS says next.
	dialer := net.Dialer{}
	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, address string) (conn net.Conn, err error) {
			_, port, _ := net.SplitHostPort(address)
			for _, ip := range ips {
				if conn, err = dialer.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port)); err == nil {
					return conn, nil
				}
			}
			return nil, err
		},
	}
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Result{Refused: "this is not an address"}
	}
	req.Header.Set("User-Agent", "Tako health check")
	res, err := client.Do(req)
	if err != nil {
		return Result{Down: explain(err)}
	}
	_ = res.Body.Close()
	if res.StatusCode >= 500 {
		return Result{Down: fmt.Sprintf("It answers with %d", res.StatusCode)}
	}
	return Result{}
}

func explain(err error) string {
	var certificate *tls.CertificateVerificationError
	switch {
	case errors.As(err, &certificate):
		return "Its certificate is not valid: " + certificate.Err.Error()
	case errors.Is(err, context.DeadlineExceeded):
		return "It does not answer in time"
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	return "It cannot be reached: " + err.Error()
}

// The addresses where clouds without a link-local one keep the secrets of a server.
var metadata = []netip.Addr{netip.MustParseAddr("100.100.100.200"), netip.MustParseAddr("fd00:ec2::254")}

// loopback is a variable for the tests, whose servers are on this machine.
var loopback = netip.Addr.IsLoopback

// refused says why no route may lead to an address. The networks are those of the node itself.
func refused(ip netip.Addr, networks []netip.Prefix) string {
	switch {
	case loopback(ip), ip.IsUnspecified():
		return "the node itself"
	case ip.IsLinkLocalUnicast(), slices.Contains(metadata, ip):
		return "for the metadata of a cloud"
	case ip.IsMulticast(), ip == netip.AddrFrom4([4]byte{255, 255, 255, 255}):
		return "not a single server"
	}
	for _, network := range networks {
		if network.Contains(ip) {
			if network.IsSingleIP() {
				return "the node itself"
			}
			return "in a network of Docker on the node"
		}
	}
	return ""
}

// nodeNetworks returns the addresses of this node, and the whole networks of Docker.
func nodeNetworks() ([]netip.Prefix, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []netip.Prefix
	for _, i := range interfaces {
		addresses, err := i.Addrs()
		if err != nil {
			return nil, err
		}
		docker := strings.HasPrefix(i.Name, "docker") || strings.HasPrefix(i.Name, "br-")
		for _, a := range addresses {
			p, err := netip.ParsePrefix(a.String())
			if err != nil {
				continue
			}
			ip := p.Addr().Unmap()
			if !docker {
				p = netip.PrefixFrom(ip, ip.BitLen())
			}
			out = append(out, p.Masked())
		}
	}
	return out, nil
}

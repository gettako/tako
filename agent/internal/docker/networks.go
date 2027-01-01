package docker

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/docker/docker/api/types/network"
)

// hostAddressesFor is how long the addresses of the host are remembered. Each look starts a container.
const hostAddressesFor = 10 * time.Minute

type hostAddresses struct {
	mu    sync.Mutex
	found []netip.Prefix
	at    time.Time
}

// NodeNetworks returns every address of the host, and the whole networks of Docker on it. The agent
// has a network of its own, so its interfaces do not show them.
func (c *Client) NodeNetworks(ctx context.Context) ([]netip.Prefix, error) {
	if c == nil || c.cli == nil {
		return nil, errors.New("docker client not available")
	}
	networks, err := c.cli.NetworkList(ctx, network.ListOptions{})
	if err != nil {
		return nil, err
	}
	out, err := c.hostAddresses(ctx)
	if err != nil {
		return nil, err
	}
	return append(dockerSubnets(networks), out...), nil
}

func (c *Client) hostAddresses(ctx context.Context) ([]netip.Prefix, error) {
	c.host.mu.Lock()
	defer c.host.mu.Unlock()
	if c.host.found != nil && time.Since(c.host.at) < hostAddressesFor {
		return c.host.found, nil
	}
	out, exit, err := c.RunHostHelperWait(ctx, "tako-host-addresses", "ip -o addr")
	if err != nil {
		return nil, err
	}
	found := parseAddresses(out)
	if exit != 0 || len(found) == 0 {
		return nil, fmt.Errorf("could not read the addresses of the node (exit %d)", exit)
	}
	c.host.found, c.host.at = found, time.Now()
	return found, nil
}

// dockerSubnets leaves out macvlan and ipvlan, whose subnet is the one of the machines around the node.
func dockerSubnets(networks []network.Summary) []netip.Prefix {
	var out []netip.Prefix
	for _, n := range networks {
		if n.Driver == "macvlan" || n.Driver == "ipvlan" {
			continue
		}
		for _, c := range n.IPAM.Config {
			if p, err := netip.ParsePrefix(c.Subnet); err == nil {
				out = append(out, p.Masked())
			}
		}
	}
	return out
}

// parseAddresses reads `ip -o addr`, such as "2: eth0    inet 192.0.2.4/24 brd 192.0.2.255 scope global".
func parseAddresses(text string) []netip.Prefix {
	var out []netip.Prefix
	for line := range strings.Lines(text) {
		f := strings.Fields(line)
		if len(f) < 4 || (f[2] != "inet" && f[2] != "inet6") {
			continue
		}
		address, _, _ := strings.Cut(f[3], "/") // one with a peer has no length
		if ip, err := netip.ParseAddr(address); err == nil {
			out = append(out, netip.PrefixFrom(ip, ip.BitLen()))
		}
	}
	return out
}

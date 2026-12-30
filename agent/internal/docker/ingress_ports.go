package docker

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
)

// IngressPortsAction asks what holds the ports that Traefik needs.
const IngressPortsAction = "ingress-ports"

// PortOwner is a program that listens on port 80 or 443 of the node.
type PortOwner struct {
	Port      int    `json:"port"`
	Name      string `json:"name"`      // of the container, or of the process
	Container bool   `json:"container"` // what Name is
}

// ingressPortsScript prints "port container-id process" for each listener, with - for no container. It
// runs in a helper with the network and the processes of the host, which the agent does not see.
const ingressPortsScript = `netstat -ltnp 2>/dev/null | awk '$6 == "LISTEN" { n = split($4, a, ":"); split($7, p, "/"); if (a[n] == 80 || a[n] == 443) print a[n], p[1] }' | sort -u |
while read -r port pid; do
  id=$(grep -oE '[0-9a-f]{64}' "/proc/$pid/cgroup" 2>/dev/null | head -n 1)
  echo "$port ${id:--} $(cat "/proc/$pid/comm" 2>/dev/null)"
done`

// IngressPorts names what listens on ports 80 and 443. An empty list means that they are free.
func (c *Client) IngressPorts(ctx context.Context) ([]PortOwner, error) {
	if c == nil || c.cli == nil {
		return nil, errors.New("docker client not available")
	}
	running, err := c.cli.ContainerList(ctx, container.ListOptions{})
	if err != nil {
		return nil, err
	}
	out, exit, err := c.RunHostHelperWait(ctx, "tako-ingress-ports", ingressPortsScript)
	if err != nil {
		return nil, err
	}
	if exit != 0 {
		return nil, errors.New("could not read the ports of the node")
	}
	return portOwners(running, out), nil
}

// portOwners puts together what Docker publishes and what the host sees. Docker itself holds a
// published port, so for those the container is named and not docker-proxy.
func portOwners(running []types.Container, listeners string) []PortOwner {
	owners := []PortOwner{}
	add := func(o PortOwner) {
		if o.Name != "" && !slices.Contains(owners, o) {
			owners = append(owners, o)
		}
	}
	names := map[string]string{}
	published := map[int]bool{}
	for _, ctr := range running {
		if len(ctr.Names) == 0 {
			continue
		}
		names[ctr.ID] = strings.TrimPrefix(ctr.Names[0], "/")
		for _, p := range ctr.Ports {
			if port := int(p.PublicPort); p.Type == "tcp" && (port == 80 || port == 443) {
				published[port] = true
				add(PortOwner{port, names[ctr.ID], true})
			}
		}
	}
	for line := range strings.Lines(listeners) {
		f := strings.SplitN(strings.TrimSpace(line), " ", 3)
		port, err := strconv.Atoi(f[0])
		if err != nil || len(f) != 3 {
			continue
		}
		if name := names[f[1]]; name != "" {
			add(PortOwner{port, name, true})
		} else if f[2] != "docker-proxy" || !published[port] {
			add(PortOwner{port, f[2], false})
		}
	}
	slices.SortStableFunc(owners, func(a, b PortOwner) int { return cmp.Compare(a.Port, b.Port) })
	return owners
}

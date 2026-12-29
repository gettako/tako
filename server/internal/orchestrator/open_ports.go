package orchestrator

import (
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"gettako.dev/tako/internal/store/db"
	"gopkg.in/yaml.v3"
)

// OpenPorts returns the TCP ports of the node that reach a service without Traefik. targets are the
// Compose services its domains point at; other parts of a stack do not count.
func OpenPorts(srv db.Service, targets []string) []string {
	if IsCompose(srv) {
		return openComposePorts(srv.ComposeFile, targets)
	}
	var out []string
	var mappings []ServicePortMapping
	_ = json.Unmarshal([]byte(srv.PortMappings), &mappings) // empty without mappings
	mapped := map[int32]bool{}
	for _, m := range mappings {
		if strings.EqualFold(m.Protocol, "udp") {
			continue
		}
		mapped[m.ContainerPort] = true
		if !onLoopback(m.HostIP) {
			out = append(out, strconv.Itoa(int(m.HostPort)))
		}
	}
	var ports []int32
	_ = json.Unmarshal([]byte(srv.Ports), &ports) // no list means no declared port
	// The agent publishes the first port only when no mapping has it.
	if srv.PublishToHost != 0 && len(ports) > 0 && !mapped[ports[0]] {
		out = append(out, strconv.Itoa(int(ports[0])))
	}
	return out
}

// RepositoryComposeOpenPorts reads published TCP ports on the node that runs the stack.
func (o *Orchestrator) RepositoryComposeOpenPorts(srv db.Service, targets, automaticDomains []string) []string {
	if !ComposeInRepository(srv) || len(targets)+len(automaticDomains) == 0 {
		return nil
	}
	ports := map[uint64]bool{}
	for _, c := range o.telemetry.composeRuntimes(srv.NodeID, srv.Slug) {
		auto := slices.ContainsFunc(c.ComposeRouteDomains, func(domain string) bool {
			return slices.Contains(automaticDomains, domain)
		})
		if c.State != "running" || (!slices.Contains(targets, c.ComposeService) && !auto) {
			continue
		}
		for _, binding := range c.PublishedPorts {
			addr, target, ok := strings.Cut(binding, "->")
			if !ok || !strings.HasSuffix(target, "/tcp") {
				continue
			}
			ip, port, err := net.SplitHostPort(addr)
			if err != nil {
				continue
			}
			if ip != "" {
				local, err := netip.ParseAddr(ip)
				if err != nil || local.Unmap().IsLoopback() {
					continue
				}
			}
			if n, err := strconv.ParseUint(port, 10, 16); err == nil && n > 0 {
				ports[n] = true
			}
		}
	}
	var out []string
	for _, port := range slices.Sorted(maps.Keys(ports)) {
		out = append(out, strconv.FormatUint(port, 10))
	}
	return out
}

func openComposePorts(raw string, targets []string) []string {
	var doc struct {
		Services map[string]struct {
			NetworkMode string `yaml:"network_mode"`
			Ports       []any  `yaml:"ports"`
		} `yaml:"services"`
	}
	if yaml.Unmarshal([]byte(raw), &doc) != nil {
		return nil // such a file cannot be deployed
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(doc.Services)) {
		svc := doc.Services[name]
		if !slices.Contains(targets, name) && !(len(doc.Services) == 1 && len(targets) > 0) {
			continue
		}
		if svc.NetworkMode == "host" {
			out = append(out, "all (network_mode: host)")
			continue
		}
		for _, p := range svc.Ports {
			if port := openComposePort(p); port != "" {
				out = append(out, port)
			}
		}
	}
	return out
}

// openComposePort returns the host side of one entry of ports, or "" when nobody outside reaches it.
func openComposePort(entry any) string {
	var ip, host, container, protocol string
	if m, ok := entry.(map[string]any); ok {
		text := func(key string) string {
			if v, ok := m[key]; ok {
				return fmt.Sprint(v)
			}
			return ""
		}
		ip, host, container, protocol = text("host_ip"), text("published"), text("target"), text("protocol")
	} else {
		var spec string
		spec, protocol, _ = strings.Cut(fmt.Sprint(entry), "/")
		container = spec
		if i := strings.LastIndex(spec, ":"); i >= 0 {
			host, container = spec[:i], spec[i+1:]
		}
		// The address in front has colons of its own when it is IPv6, and so has ${PORT:-80}.
		if i := strings.LastIndex(host, "]:"); i >= 0 {
			ip, host = host[:i+1], host[i+2:]
		} else if before, after, ok := strings.Cut(host, ":"); ok && !strings.HasPrefix(before, "$") {
			ip, host = before, after
		}
	}
	switch {
	case strings.EqualFold(protocol, "udp") || onLoopback(ip):
		return ""
	case host == "":
		return "random (" + container + ")"
	}
	return host
}

func onLoopback(ip string) bool {
	addr, err := netip.ParseAddr(strings.Trim(strings.TrimSpace(ip), "[]"))
	return err == nil && addr.IsLoopback()
}

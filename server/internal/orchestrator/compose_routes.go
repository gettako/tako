package orchestrator

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"gettako.dev/tako/internal/store/db"
	"gopkg.in/yaml.v3"
)

// ComposeRoute routes domains to one port of one Compose service. It is the unit sent to the
// agent (sync-routes "routes" and the _TAKO_DOMAIN_ROUTES deploy variable).
type ComposeRoute struct {
	TargetService string   `json:"targetService,omitempty"`
	TargetPort    int      `json:"targetPort"`
	Domains       []string `json:"domains"`
	EnableTLS     bool     `json:"enableTls"`
	// Hosts marks the domains that stay on plain HTTP.
	Hosts map[string]HostRoute `json:"hosts,omitempty"`
}

// HostRoute is what one domain sets apart from the rest of its service.
type HostRoute struct {
	Port  int  `json:"port,omitempty"`  // 0 is the port of the service
	Plain bool `json:"plain,omitempty"` // HTTP only, whatever the other domains use
}

// ComposeServicePorts returns each service of a compose file with the container ports it declares
// through expose/ports. Ports are only a hint for the UI; any port can be routed.
func ComposeServicePorts(raw string) (map[string][]int, error) {
	var doc struct {
		Services map[string]struct {
			Expose []any `yaml:"expose"`
			Ports  []any `yaml:"ports"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return nil, fmt.Errorf("invalid composeFile YAML: %w", err)
	}
	out := make(map[string][]int, len(doc.Services))
	for name, svc := range doc.Services {
		seen := map[int]bool{}
		ports := []int{}
		add := func(p int) {
			if p > 0 && p <= 65535 && !seen[p] {
				seen[p] = true
				ports = append(ports, p)
			}
		}
		for _, e := range svc.Expose {
			add(parseComposePort(fmt.Sprint(e)))
		}
		for _, p := range svc.Ports {
			if m, ok := p.(map[string]any); ok {
				add(parseComposePort(fmt.Sprint(m["target"])))
				continue
			}
			add(parseComposePort(fmt.Sprint(p)))
		}
		sort.Ints(ports)
		out[name] = ports
	}
	return out, nil
}

// parseComposePort extracts the container port of "8080:80/tcp", "80" or "127.0.0.1:8080:80".
func parseComposePort(s string) int {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "/"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, ":"); i >= 0 {
		s = s[i+1:]
	}
	n, _ := strconv.Atoi(s)
	return n
}

// ResolveDomainTarget validates the compose service a domain should route to. Compose services
// need a target (a single-service stack defaults to it); other services must not have one.
func ResolveDomainTarget(srv db.Service, target string) (string, error) {
	target = strings.TrimSpace(target)
	if ComposeInRepository(srv) {
		if target != "" && !composeServiceName.MatchString(target) {
			return "", fmt.Errorf("invalid compose service %q", target)
		}
		return target, nil // the agent has the file: it checks the target, or finds it by port
	}
	if strings.TrimSpace(srv.ComposeFile) == "" {
		if target != "" {
			return "", fmt.Errorf("targetService only applies to Docker Compose services")
		}
		return "", nil
	}
	svcs, err := ComposeServicePorts(srv.ComposeFile)
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(svcs))
	for n := range svcs {
		names = append(names, n)
	}
	sort.Strings(names)
	if target == "" && len(names) == 1 {
		return names[0], nil
	}
	if target == "" {
		return "", fmt.Errorf("targetService is required for a Compose service; choose one of: %s", strings.Join(names, ", "))
	}
	if _, ok := svcs[target]; !ok {
		return "", fmt.Errorf("compose service %q not found; available: %s", target, strings.Join(names, ", "))
	}
	return target, nil
}

// BuildComposeRoutes groups a Compose service's domains by target service and port. extra domains
// (the sslip.io preview/canonical hostnames) follow the primary domain. It returns nil for
// non-Compose services, which keep the single-target legacy payload.
func BuildComposeRoutes(srv db.Service, doms []db.ServiceDomain, extra []string) ([]ComposeRoute, error) {
	inRepository := ComposeInRepository(srv)
	if strings.TrimSpace(srv.ComposeFile) == "" && !inRepository {
		return nil, nil
	}
	svcs, err := ComposeServicePorts(srv.ComposeFile)
	if err != nil {
		return nil, err
	}
	appPort := 80
	var declared []int64
	_ = json.Unmarshal([]byte(srv.Ports), &declared) // no list means no declared port
	if inRepository && len(declared) > 0 && declared[0] > 0 {
		appPort = int(declared[0])
	}
	var routes []ComposeRoute
	index := map[string]int{}
	primary := -1
	for _, d := range doms {
		host := strings.TrimSpace(d.Domain)
		if host == "" {
			continue
		}
		if d.TargetService != "" && !inRepository {
			if _, ok := svcs[d.TargetService]; !ok {
				return nil, fmt.Errorf("domain %s targets compose service %q which is not in the compose file", host, d.TargetService)
			}
		}
		port := int(d.Port)
		// 80 and 443 are what a domain without a target gets when nobody chose a port.
		if port <= 0 || (inRepository && d.TargetService == "" && (port == 80 || port == 443)) {
			port = appPort
		}
		key := fmt.Sprintf("%s:%d", d.TargetService, port)
		i, ok := index[key]
		if !ok {
			i = len(routes)
			index[key] = i
			routes = append(routes, ComposeRoute{TargetService: d.TargetService, TargetPort: port})
		}
		routes[i].Domains = append(routes[i].Domains, host)
		if d.Ssl != 0 && !strings.HasSuffix(host, ".sslip.io") && !strings.HasSuffix(host, ".nip.io") {
			routes[i].EnableTLS = true
		}
		if d.Ssl == 0 {
			if routes[i].Hosts == nil {
				routes[i].Hosts = map[string]HostRoute{}
			}
			routes[i].Hosts[host] = HostRoute{Plain: true}
		}
		if d.IsPrimary != 0 || primary < 0 {
			primary = i
		}
	}
	if len(extra) > 0 {
		if primary < 0 {
			routes = append(routes, ComposeRoute{TargetPort: appPort})
			primary = 0
		}
		routes[primary].Domains = append(routes[primary].Domains, extra...)
	}
	return routes, nil
}

// defaultDomainPort is the port a domain routes to when nobody chose one: what the service, or the
// targeted compose service, says it listens on.
func defaultDomainPort(srv db.Service, target string) int64 {
	if target != "" {
		if svcs, err := ComposeServicePorts(srv.ComposeFile); err == nil && len(svcs[target]) > 0 {
			return int64(svcs[target][0])
		}
	}
	var ports []int64
	_ = json.Unmarshal([]byte(srv.Ports), &ports) // no list means no declared port
	if len(ports) > 0 && ports[0] > 0 {
		return ports[0]
	}
	return 80
}

// composeServiceName is what Compose accepts as the name of a service.
var composeServiceName = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

// ComposeInRepository reports a Compose stack whose file only exists in its repository, so the
// server does not know its services.
func ComposeInRepository(srv db.Service) bool {
	return strings.TrimSpace(srv.ComposeFile) == "" && IsCompose(srv)
}

// IsCompose reports whether a service is a Docker Compose stack.
func IsCompose(srv db.Service) bool {
	return NormalizeServiceType(srv.Type, srv.Image, srv.Repository, srv.ComposeFile) == "compose"
}

// WhyNoCertificate says why Let's Encrypt cannot give host a certificate over HTTP, or returns "".
// The agent serves such a host over plain HTTP.
func WhyNoCertificate(host string) string {
	switch {
	case strings.HasPrefix(host, "*."):
		return host + " cannot use HTTPS: a wildcard certificate needs a DNS check, which Tako does not do. Turn HTTPS off for it, or add each subdomain on its own."
	case host == "localhost" || strings.HasSuffix(host, ".localhost"):
		return host + " cannot use HTTPS: no certificate can be issued for it. Turn HTTPS off for it."
	}
	return ""
}

// PathRoute is a domain restricted to a path prefix. It is sent to the agent separately from the
// plain domain list so the host is not also routed as a catch-all.
type PathRoute struct {
	Domain       string `json:"domain"`
	Path         string `json:"path"`
	InternalPath string `json:"internalPath,omitempty"`
	Port         int    `json:"port,omitempty"` // 0 is the port of the service
	EnableTLS    bool   `json:"enableTls"`
}

// routesOf splits the domains of a service into whole hosts and path routes, and returns what
// single hosts set for themselves.
func routesOf(srv db.Service, doms []db.ServiceDomain) (hosts []string, paths []PathRoute, own map[string]HostRoute) {
	compose := strings.TrimSpace(srv.ComposeFile) != "" || IsCompose(srv)
	var ports []int64
	_ = json.Unmarshal([]byte(srv.Ports), &ports) // no list means no declared port
	own = map[string]HostRoute{}
	for _, d := range doms {
		host := strings.TrimSpace(d.Domain)
		if host == "" {
			continue
		}
		port := int(d.Port)
		// 80 and 443 are what a domain gets when nobody chose a port, so they only count when the
		// service declares them.
		if (len(ports) > 0 && d.Port == ports[0]) || ((d.Port == 80 || d.Port == 443) && !slices.Contains(ports, d.Port)) {
			port = 0
		}
		if srv.Type == TypeExternal {
			port = 0 // its address has the port
		}
		if pr, ok := pathRouteOf(d, compose); ok {
			pr.Port = port
			paths = append(paths, pr)
			continue
		}
		hosts = append(hosts, host)
		if r := (HostRoute{Port: port, Plain: d.Ssl == 0}); r != (HostRoute{}) {
			own[host] = r
		}
	}
	return hosts, paths, own
}

// pathRouteOf reports whether d is routed only under a path prefix. Compose services keep their
// own routing and ignore paths.
func pathRouteOf(d db.ServiceDomain, compose bool) (PathRoute, bool) {
	path := strings.TrimRight(strings.TrimSpace(d.Path), "/")
	if compose || path == "" {
		return PathRoute{}, false
	}
	host := strings.TrimSpace(d.Domain)
	return PathRoute{
		Domain:       host,
		Path:         path,
		InternalPath: d.InternalPath,
		EnableTLS:    d.Ssl != 0 && !strings.HasSuffix(host, ".sslip.io") && !strings.HasSuffix(host, ".nip.io"),
	}, true
}

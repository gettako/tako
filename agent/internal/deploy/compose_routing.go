package deploy

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gettako.dev/tako/agent/internal/docker"
	"gettako.dev/tako/agent/internal/traefik"
	"gopkg.in/yaml.v3"
)

// RouteCompose writes the domain routes of a Compose service, each to the containers of its target.
// fallback is where a route without a known target goes: the container names of the service, or none
// for the name of the project.
func (e *Executor) RouteCompose(ctx context.Context, dynamicDir, serviceName string, routes []traefik.ComposeRoute, maintenance bool, auth traefik.DomainAuth, limit traefik.RateLimit, fallback []string, sendLog func(step, msg string, isError bool)) error {
	projectName := composeProjectName(serviceName)
	resolve := func(service string) []string {
		if service == "" {
			return fallback
		}
		if e.dockerCli == nil {
			return nil
		}
		all, err := e.dockerCli.ListContainers(ctx, false)
		if err != nil {
			return nil
		}
		return docker.ComposeServiceContainers(all, projectName, service)
	}
	content, _ := os.ReadFile(filepath.Join(composeBaseDir(), projectName, "compose.yml"))
	routes = withComposeTargets(routes, func(port int) string {
		service := composeServiceOnPort(content, port)
		if len(resolve(service)) == 0 {
			return "" // stopped: only a chosen target may fail the route
		}
		return service
	})
	for _, r := range routes {
		if r.TargetService == "" && len(r.Domains) > 0 {
			sendLog("Routing", fmt.Sprintf("Warning: no single running compose service declares port %[2]d, so %[1]s may not reach one. Choose its container under Domains.", strings.Join(r.Domains, ", "), r.TargetPort), false)
		}
	}
	// Traefik only sits on tako-network. A service with networks of its own is not on it, so attach
	// every route target before the route is written.
	if err := e.attachRouteTargets(ctx, routes, projectName, sendLog); err != nil {
		return err
	}
	return traefik.WriteComposeRoutes(dynamicDir, serviceName, projectName, routes, maintenance, auth, limit, resolve)
}

// withComposeTargets gives each route without a target the compose service that answers on its port.
// Routes that end up at the same service and port become one, because they share a config file.
func withComposeTargets(routes []traefik.ComposeRoute, serviceOn func(port int) string) []traefik.ComposeRoute {
	var out []traefik.ComposeRoute
	for _, r := range routes {
		if r.TargetService == "" {
			r.TargetService = serviceOn(r.TargetPort)
		}
		i := slices.IndexFunc(out, func(o traefik.ComposeRoute) bool {
			return o.TargetService == r.TargetService && o.TargetPort == r.TargetPort
		})
		if i < 0 {
			out = append(out, r)
			continue
		}
		out[i].Domains = append(slices.Clone(out[i].Domains), r.Domains...)
		out[i].EnableTLS = out[i].EnableTLS || r.EnableTLS
		hosts := map[string]traefik.HostRoute{}
		for _, from := range []map[string]traefik.HostRoute{out[i].Hosts, r.Hosts} {
			for host, own := range from {
				hosts[host] = own
			}
		}
		out[i].Hosts = hosts
	}
	return out
}

// composeServiceOnPort returns the service of a compose file that answers on port: the only one
// there is, or the only one that declares the port through expose or ports. Otherwise "".
func composeServiceOnPort(content []byte, port int) string {
	var file struct {
		Services map[string]struct {
			Expose []any `yaml:"expose"`
			Ports  []any `yaml:"ports"`
		} `yaml:"services"`
	}
	if yaml.Unmarshal(content, &file) != nil {
		return ""
	}
	var found []string
	for name, svc := range file.Services {
		if len(file.Services) == 1 {
			return name
		}
		if slices.ContainsFunc(append(svc.Expose, svc.Ports...), func(p any) bool { return composeContainerPort(p) == port }) {
			found = append(found, name)
		}
	}
	if len(found) != 1 {
		return ""
	}
	return found[0]
}

// composeContainerPort reads the container port of an expose or ports entry: 80, "8080:80/tcp" or
// {target: 80}. A UDP port cannot answer HTTP and reads as 0.
func composeContainerPort(entry any) int {
	if m, ok := entry.(map[string]any); ok {
		if m["protocol"] == "udp" {
			return 0
		}
		entry = m["target"]
	}
	text, protocol, _ := strings.Cut(fmt.Sprint(entry), "/")
	if protocol == "udp" {
		return 0
	}
	n, _ := strconv.Atoi(text[strings.LastIndex(text, ":")+1:])
	return n
}

// attachRouteTargets connects each container a domain route points at to tako-network, so
// Traefik can reach it even when the compose file defines networks of its own. Containers
// already on the network are left alone.
func (e *Executor) attachRouteTargets(ctx context.Context, routes []traefik.ComposeRoute, projectName string, sendLog func(step, msg string, isError bool)) error {
	if e.dockerCli == nil {
		return nil
	}
	all, err := e.dockerCli.ListContainers(ctx, false)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	for _, route := range routes {
		if route.TargetService == "" || len(route.Domains) == 0 {
			continue
		}
		for _, c := range all {
			if c.Labels["com.docker.compose.project"] != projectName || c.Labels["com.docker.compose.service"] != route.TargetService || len(c.Names) == 0 {
				continue
			}
			name := strings.TrimPrefix(c.Names[0], "/")
			if seen[name] {
				continue
			}
			seen[name] = true
			if c.NetworkSettings != nil {
				if _, ok := c.NetworkSettings.Networks[takoNetwork]; ok {
					continue
				}
			}
			if err := e.dockerCli.NetworkConnect(ctx, takoNetwork, name, nil); err != nil && !strings.Contains(err.Error(), "already exists") {
				return fmt.Errorf("attach %s to %s: %w", name, takoNetwork, err)
			}
			sendLog("Routing", fmt.Sprintf("Attached %s to %s so the ingress can reach it", name, takoNetwork), false)
		}
	}
	return nil
}

package traefik

import (
	"fmt"
	"strings"
)

// ComposeRoute routes a set of domains to one port of one Compose service.
// An empty TargetService is a legacy route created before targets existed.
type ComposeRoute struct {
	TargetService string   `json:"targetService,omitempty"`
	TargetPort    int      `json:"targetPort"`
	Domains       []string `json:"domains"`
	EnableTLS     bool     `json:"enableTls"`
	// Hosts marks the domains that stay on plain HTTP.
	Hosts map[string]HostRoute `json:"hosts,omitempty"`
}

// WriteComposeRoutes replaces every dynamic config of serviceName with one file per route.
// resolve returns the container hostnames of a Compose service (empty service = legacy route,
// where nil means "use legacyHost"). A targeted route whose service has no container is an
// error and nothing is written, so a bad target never silently drops or misroutes traffic.
func WriteComposeRoutes(dir, serviceName, legacyHost string, routes []ComposeRoute, maintenance bool, auth DomainAuth, limit RateLimit, resolve func(service string) []string) error {
	type resolved struct {
		route ComposeRoute
		hosts []string
	}
	var plan []resolved
	for _, r := range routes {
		if len(r.Domains) == 0 || r.TargetPort <= 0 {
			continue
		}
		hosts := resolve(r.TargetService)
		if r.TargetService != "" && len(hosts) == 0 {
			return fmt.Errorf("compose service %q has no running container for %s", r.TargetService, strings.Join(r.Domains, ", "))
		}
		plan = append(plan, resolved{r, hosts})
	}
	if err := RemoveDynamicConfig(dir, serviceName); err != nil {
		return err
	}
	for _, p := range plan {
		name := serviceName
		if p.route.TargetService != "" {
			name = fmt.Sprintf("%s-%s-%d", serviceName, SanitizeName(p.route.TargetService), p.route.TargetPort)
		}
		err := WriteDynamicConfig(dir, RouteConfig{
			ServiceName:     serviceName,
			ConfigName:      name,
			ContainerName:   legacyHost,
			ContainerNames:  p.hosts,
			Domains:         p.route.Domains,
			TargetPort:      p.route.TargetPort,
			EnableTLS:       p.route.EnableTLS,
			Hosts:           p.route.Hosts,
			Network:         "tako-network",
			MaintenanceMode: maintenance,
			Auth:            auth,
			RateLimit:       limit,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

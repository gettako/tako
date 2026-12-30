// Package traefik provides generators for Traefik v3 dynamic file-based configs
// supporting HTTP, HTTPS (Let's Encrypt), and preview domains.
package traefik

import (
	"fmt"
	"regexp"
	"strings"
)

var nameSanitizer = regexp.MustCompile(`[^a-zA-Z0-9_\-]`)

// RouteConfig specifies routing parameters for Traefik ingress, including domain names,
// target ports, TLS termination resolver, middlewares, and health check intervals.
type RouteConfig struct {
	ServiceName    string
	ConfigName     string
	ContainerName  string
	ContainerNames []string
	Domains        []string
	TargetPort     int
	// Upstream is the address of a service outside Tako, which takes the place of the containers.
	Upstream     string
	EnableTLS    bool
	ForceHTTPS   bool
	CertResolver string
	Network      string
	Middlewares  []string
	PathPrefix   string
	PathRoutes   []PathRoute
	// Hosts holds what a domain sets for itself; the others use TargetPort and EnableTLS.
	Hosts map[string]HostRoute
	// Auth protects hosts with HTTP basic auth.
	Auth DomainAuth
	// RateLimit holds back an address that sends too much.
	RateLimit RateLimit
	// Priority ranks the plain HTTP router when several files claim the same host. 0 means
	// DefaultPriority; per-commit preview files use PreviewPriority so they never outrank the
	// canonical file of the live deployment.
	Priority            int
	MaintenanceMode     bool
	HealthCheckPath     string
	HealthCheckInterval int
	HealthCheckTimeout  int
}

// DefaultPriority is the router priority of a service's own routing file.
const DefaultPriority = 100

// PreviewPriority is the router priority of a per-commit preview file: below DefaultPriority, and
// above the router that containers from older agents declare for the same host through Docker
// labels, whose priority is the length of its rule. That router knows nothing about basic auth.
const PreviewPriority = 99

// HostRoute is what one domain sets apart from the rest of its service.
type HostRoute struct {
	Port  int  `json:"port,omitempty"`  // 0 is the port of the service
	Plain bool `json:"plain,omitempty"` // HTTP only, whatever the other domains use
}

// PathRoute routes requests for one domain under Path to the service. InternalPath is what the
// service sees in place of Path; "" or "/" strips the prefix, and equal to Path leaves it as is.
type PathRoute struct {
	Domain       string `json:"domain"`
	Path         string `json:"path"`
	InternalPath string `json:"internalPath,omitempty"`
	Port         int    `json:"port,omitempty"` // 0 is the port of the service
	EnableTLS    bool   `json:"enableTls"`
}

// SanitizeName cleans up service name for Traefik router/service identifiers.
func SanitizeName(s string) string {
	s = nameSanitizer.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// IsWildcardDomain reports whether domain is served over plain HTTP because Let's Encrypt cannot give
// it a certificate: names of a public DNS wildcard provider, *.domains and localhost.
func IsWildcardDomain(d string) bool {
	t := strings.TrimSpace(d)
	if strings.HasPrefix(t, "*.") || t == "localhost" || strings.HasSuffix(t, ".localhost") {
		return true
	}
	return strings.HasSuffix(t, ".sslip.io") || strings.HasSuffix(t, ".nip.io") || strings.HasSuffix(t, ".xip.io")
}

// BuildHostRule builds a Traefik v3 Host(...) || Host(...) router rule.
func BuildHostRule(domains []string, pathPrefix string) string {
	var rules []string
	for _, d := range domains {
		if trimmed := strings.TrimSpace(d); trimmed != "" {
			rules = append(rules, fmt.Sprintf("Host(`%s`)", trimmed))
		}
	}
	rule := strings.Join(rules, " || ")
	if pathPrefix != "" {
		rule = fmt.Sprintf("(%s) && PathPrefix(`%s`)", rule, pathPrefix)
	}
	return rule
}

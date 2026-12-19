// Package traefik provides generators for Traefik v3 dynamic file-based configs
// and Docker container labels, supporting HTTP, HTTPS (Let's Encrypt), and preview domains.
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
	EnableTLS      bool
	ForceHTTPS     bool
	CertResolver   string
	Network        string
	Middlewares    []string
	PathPrefix     string
	PathRoutes     []PathRoute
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

// PreviewPriority is the router priority of a per-commit preview file, below DefaultPriority.
const PreviewPriority = 50

// PathRoute routes requests for one domain under Path to the service. InternalPath is what the
// service sees in place of Path; "" or "/" strips the prefix, and equal to Path leaves it as is.
type PathRoute struct {
	Domain       string `json:"domain"`
	Path         string `json:"path"`
	InternalPath string `json:"internalPath,omitempty"`
	EnableTLS    bool   `json:"enableTls"`
}

// SanitizeName cleans up service name for Traefik router/service identifiers.
func SanitizeName(s string) string {
	s = nameSanitizer.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// IsWildcardDomain reports whether domain uses a public DNS wildcard provider.
func IsWildcardDomain(d string) bool {
	t := strings.TrimSpace(d)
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

// GenerateLabels builds a standard map of Traefik v3 Docker container labels.
func GenerateLabels(cfg RouteConfig) map[string]string {
	labels := make(map[string]string)
	if len(cfg.Domains) == 0 || cfg.TargetPort <= 0 {
		return labels
	}

	routerName := SanitizeName(cfg.ServiceName)
	if cfg.ConfigName != "" {
		routerName = SanitizeName(cfg.ConfigName)
	}
	if routerName == "" {
		routerName = "app"
	}

	network := cfg.Network
	if network == "" {
		network = "tako-network"
	}

	certResolver := cfg.CertResolver
	if certResolver == "" {
		certResolver = "letsencrypt"
	}

	labels["traefik.enable"] = "true"
	labels["traefik.docker.network"] = network
	labels[fmt.Sprintf("traefik.http.routers.%s.rule", routerName)] = BuildHostRule(cfg.Domains, cfg.PathPrefix)

	// TLS / Entrypoints
	if cfg.EnableTLS {
		labels[fmt.Sprintf("traefik.http.routers.%s.entrypoints", routerName)] = "websecure"
		labels[fmt.Sprintf("traefik.http.routers.%s.tls", routerName)] = "true"
		labels[fmt.Sprintf("traefik.http.routers.%s.tls.certresolver", routerName)] = certResolver
	} else {
		labels[fmt.Sprintf("traefik.http.routers.%s.entrypoints", routerName)] = "web"
	}

	// Service loadbalancer port
	labels[fmt.Sprintf("traefik.http.services.%s.loadbalancer.server.port", routerName)] = fmt.Sprintf("%d", cfg.TargetPort)

	// Middlewares
	if len(cfg.Middlewares) > 0 {
		labels[fmt.Sprintf("traefik.http.routers.%s.middlewares", routerName)] = strings.Join(cfg.Middlewares, ",")
	}

	// 1-Click Maintenance Mode error middleware
	if cfg.MaintenanceMode {
		AddMaintenanceMiddleware(labels, routerName)
	}

	// Configurable Traefik Load Balancer Health Check Probe
	if cfg.HealthCheckPath != "" {
		labels[fmt.Sprintf("traefik.http.services.%s.loadbalancer.healthcheck.path", routerName)] = cfg.HealthCheckPath
		interval := cfg.HealthCheckInterval
		if interval <= 0 {
			interval = 15
		}
		labels[fmt.Sprintf("traefik.http.services.%s.loadbalancer.healthcheck.interval", routerName)] = fmt.Sprintf("%ds", interval)
		timeout := cfg.HealthCheckTimeout
		if timeout <= 0 {
			timeout = 5
		}
		labels[fmt.Sprintf("traefik.http.services.%s.loadbalancer.healthcheck.timeout", routerName)] = fmt.Sprintf("%ds", timeout)
	}

	return labels
}

// AddMaintenanceMiddleware adds Traefik error middleware routing HTTP errors/maintenance to /maintenance.
func AddMaintenanceMiddleware(labels map[string]string, serviceName string) {
	name := SanitizeName(serviceName)
	mwName := fmt.Sprintf("%s-maintenance", name)
	labels[fmt.Sprintf("traefik.http.middlewares.%s.errors.status", mwName)] = "500-599"
	labels[fmt.Sprintf("traefik.http.middlewares.%s.errors.service", mwName)] = "tako-maintenance"
	labels[fmt.Sprintf("traefik.http.middlewares.%s.errors.query", mwName)] = "/maintenance"

	appendMiddleware(labels, name, mwName)
}

// AddRateLimitMiddleware adds a rate limiting middleware definition and attaches it to the router.
func AddRateLimitMiddleware(labels map[string]string, serviceName string, average, burst int) {
	name := SanitizeName(serviceName)
	mwName := fmt.Sprintf("%s-ratelimit", name)
	labels[fmt.Sprintf("traefik.http.middlewares.%s.ratelimit.average", mwName)] = fmt.Sprintf("%d", average)
	labels[fmt.Sprintf("traefik.http.middlewares.%s.ratelimit.burst", mwName)] = fmt.Sprintf("%d", burst)

	appendMiddleware(labels, name, mwName)
}

// AddRedirectRegexMiddleware adds a URL redirect regex middleware definition.
func AddRedirectRegexMiddleware(labels map[string]string, serviceName, regex, replacement string) {
	name := SanitizeName(serviceName)
	mwName := fmt.Sprintf("%s-redirect", name)
	labels[fmt.Sprintf("traefik.http.middlewares.%s.redirectregex.regex", mwName)] = regex
	labels[fmt.Sprintf("traefik.http.middlewares.%s.redirectregex.replacement", mwName)] = replacement

	appendMiddleware(labels, name, mwName)
}

// appendMiddleware safely joins a middleware name to the router's comma-separated middleware list.
func appendMiddleware(labels map[string]string, routerName, mwName string) {
	key := fmt.Sprintf("traefik.http.routers.%s.middlewares", routerName)
	existing, ok := labels[key]
	if !ok || existing == "" {
		labels[key] = mwName
	} else {
		labels[key] = existing + "," + mwName
	}
}

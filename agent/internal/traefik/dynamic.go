// Package traefik provides dynamic YAML config generation for Traefik reverse proxy.
package traefik

import (
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gettako.dev/tako/agent/internal/placeholder"
)

// normalizePath returns p with a single leading slash and no trailing slash ("" becomes "/").
func normalizePath(p string) string {
	p = "/" + strings.Trim(strings.TrimSpace(p), "/")
	return p
}

func writeMiddlewares(b *strings.Builder, names []string) {
	if len(names) == 0 {
		return
	}
	b.WriteString("      middlewares:\n")
	for _, m := range names {
		b.WriteString(fmt.Sprintf("        - %s\n", m))
	}
}

// WriteDynamicConfig generates and saves a Traefik v3 dynamic YAML routing file.
// - Production custom domains (cfg.EnableTLS=true): HTTPS router + HTTP→HTTPS redirect router.
// - Preview sslip.io domains (cfg.EnableTLS=false): plain HTTP router only.
// The backend URL always uses the actual Docker container hostname: tako-app-<serviceName>.
func WriteDynamicConfig(dir string, cfg RouteConfig) error {
	if dir == "" || (len(cfg.Domains) == 0 && len(cfg.PathRoutes) == 0) || cfg.TargetPort <= 0 {
		return nil
	}

	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create dynamic config directory: %w", err)
	}

	name := SanitizeName(cfg.ServiceName)
	if name == "" {
		name = "app"
	}

	configName := name
	if cfg.ConfigName != "" {
		configName = SanitizeName(cfg.ConfigName)
	}

	certResolver := cfg.CertResolver
	if certResolver == "" {
		certResolver = "letsencrypt"
	}

	// Actual Docker container hostname is tako-app-<serviceName> (unless ContainerName is set)
	containerHost := cfg.ContainerName
	if containerHost == "" {
		containerHost = "tako-app-" + name
	}

	// Split domains into TLS-capable (custom) and preview (sslip.io / plain HTTP)
	var tlsDomains, httpDomains []string
	for _, d := range cfg.Domains {
		trimmed := strings.TrimSpace(d)
		if trimmed == "" {
			continue
		}
		if IsWildcardDomain(trimmed) || cfg.Hosts[trimmed].Plain {
			httpDomains = append(httpDomains, trimmed)
		} else {
			tlsDomains = append(tlsDomains, trimmed)
		}
	}

	// If EnableTLS is explicitly false, all domains go to HTTP
	if !cfg.EnableTLS {
		httpDomains = append(httpDomains, tlsDomains...)
		tlsDomains = nil
	}

	protection, err := readProtection(dir)
	if err != nil {
		return err
	}
	closed, protected := protection[cfg.ServiceName]
	secureMaintenance := cfg.MaintenanceMode && (len(tlsDomains) > 0 || slices.ContainsFunc(cfg.PathRoutes, func(r PathRoute) bool {
		return r.EnableTLS && cfg.EnableTLS && !IsWildcardDomain(r.Domain)
	}))
	fugu := fuguRoute{service: cfg.ServiceName, on: protected && (!cfg.MaintenanceMode || secureMaintenance), closed: closed}
	route := func(service string, tls bool, r lockedRoute) (string, []string) {
		middlewares := r.middlewares
		if cfg.MaintenanceMode && !tls {
			if secureMaintenance {
				service = configName + "_maintenance_page"
			}
			middlewares = append(slices.Clone(middlewares), configName+"_maintenance")
		} else {
			if cfg.MaintenanceMode {
				middlewares = append([]string{configName + "_maintenance_gate"}, middlewares...)
			}
			if cfg.Upstream != "" {
				middlewares = append(slices.Clone(middlewares), configName+"_external")
			}
			service, middlewares = fugu.target(service), fugu.middlewares(service, middlewares)
		}
		return service, cfg.RateLimit.middlewares(configName, r.proxied, middlewares)
	}

	auth := &authGroups{auth: cfg.Auth, configName: configName}
	ports := &portServices{cfg: cfg, configName: configName, ports: []int{cfg.TargetPort}}

	var b strings.Builder
	b.WriteString(generatedFor + cfg.ServiceName + "\n")
	if marker := protection.marker(cfg.ServiceName); marker != "" {
		b.WriteString(marker + "\n")
	}
	b.WriteString("http:\n")
	b.WriteString("  routers:\n")

	// TLS (HTTPS) routers for production custom domains
	if len(tlsDomains) > 0 {
		tlsRule := BuildHostRule(tlsDomains, cfg.PathPrefix)

		// HTTPS router
		for _, p := range ports.split(tlsDomains) {
			for _, g := range auth.split(p.domains, cfg.Middlewares) {
				for _, r := range cfg.RateLimit.routes(auth.routes(once(cfg, BuildHostRule(g.domains, cfg.PathPrefix)), g.middlewares, g.locked)) {
					b.WriteString(fmt.Sprintf("    %s-secure%s%s:\n", p.service, g.suffix, r.suffix))
					b.WriteString(fmt.Sprintf("      rule: \"%s\"\n", r.rule))
					b.WriteString("      entryPoints:\n        - websecure\n")
					b.WriteString("      priority: 100\n")
					b.WriteString(fmt.Sprintf("      tls:\n        certResolver: %s\n", certResolver))
					target, middlewares := route(p.service, true, r)
					b.WriteString(fmt.Sprintf("      service: %s\n", target))
					writeMiddlewares(&b, middlewares)
				}
			}
		}

		// HTTP→HTTPS redirect router for custom domains
		b.WriteString(fmt.Sprintf("    %s-web:\n", configName))
		b.WriteString(fmt.Sprintf("      rule: \"%s\"\n", tlsRule))
		b.WriteString("      entryPoints:\n        - web\n")
		b.WriteString("      priority: 100\n")
		b.WriteString(fmt.Sprintf("      middlewares:\n        - %s-redirect-ssl\n", configName))
		b.WriteString(fmt.Sprintf("      service: %s\n", configName))
	}

	// Plain HTTP routers for sslip.io / nip.io preview domains
	for _, p := range ports.split(httpDomains) {
		for _, g := range auth.split(p.domains, cfg.Middlewares) {
			priority := cfg.Priority
			if priority <= 0 {
				priority = DefaultPriority
			}
			for _, r := range cfg.RateLimit.routes(auth.routes(once(cfg, BuildHostRule(g.domains, cfg.PathPrefix)), g.middlewares, g.locked)) {
				b.WriteString(fmt.Sprintf("    %s-preview%s%s:\n", p.service, g.suffix, r.suffix))
				b.WriteString(fmt.Sprintf("      rule: \"%s\"\n", r.rule))
				b.WriteString("      entryPoints:\n        - web\n")
				b.WriteString(fmt.Sprintf("      priority: %d\n", priority))
				target, middlewares := route(p.service, false, r)
				b.WriteString(fmt.Sprintf("      service: %s\n", target))
				writeMiddlewares(&b, middlewares)
			}
		}
	}

	// Path-restricted routers outrank the host catch-all routers above.
	var pathMiddlewares strings.Builder
	needsRedirect := len(tlsDomains) > 0
	for i, pr := range cfg.PathRoutes {
		host, path := strings.TrimSpace(pr.Domain), normalizePath(pr.Path)
		if host == "" || path == "/" {
			continue
		}
		rule := fmt.Sprintf("Host(`%s`) && PathPrefix(`%s`)", host, path)
		priority := 200 + len(path)
		var mws []string
		mw := auth.middleware(host)
		if mw != "" {
			mws = append(mws, mw)
		}
		internal := normalizePath(pr.InternalPath)
		if internal != path {
			mwName := fmt.Sprintf("%s-path%d", configName, i)
			if internal == "/" {
				pathMiddlewares.WriteString(fmt.Sprintf("    %s:\n      stripPrefix:\n        prefixes:\n          - \"%s\"\n", mwName, path))
			} else {
				pathMiddlewares.WriteString(fmt.Sprintf("    %s:\n      replacePathRegex:\n        regex: \"^%s(/.*)?$\"\n        replacement: \"%s$1\"\n", mwName, regexp.QuoteMeta(path), internal))
			}
			mws = append(mws, mwName)
		}
		writeRouter := func(name string, entry string, tls bool, extra []string) {
			service := ports.service(pr.Port)
			for _, r := range cfg.RateLimit.routes(auth.routes(once(cfg, rule), append(append([]string{}, extra...), cfg.Middlewares...), mw != "")) {
				b.WriteString(fmt.Sprintf("    %s%s:\n      rule: \"%s\"\n      entryPoints:\n        - %s\n      priority: %d\n", name, r.suffix, r.rule, entry, priority))
				if tls {
					b.WriteString(fmt.Sprintf("      tls:\n        certResolver: %s\n", certResolver))
				}
				target, middlewares := route(service, tls, r)
				b.WriteString(fmt.Sprintf("      service: %s\n", target))
				writeMiddlewares(&b, middlewares)
			}
		}
		if pr.EnableTLS && cfg.EnableTLS && !IsWildcardDomain(host) {
			writeRouter(fmt.Sprintf("%s-path%d-secure", configName, i), "websecure", true, mws)
			b.WriteString(fmt.Sprintf("    %s-path%d-web:\n      rule: \"%s\"\n      entryPoints:\n        - web\n      priority: %d\n      middlewares:\n        - %s-redirect-ssl\n      service: %s\n", configName, i, rule, priority, configName, configName))
			needsRedirect = true
		} else {
			writeRouter(fmt.Sprintf("%s-path%d", configName, i), "web", false, mws)
		}
	}

	// Middleware definitions (must be after all routers)
	if needsRedirect || pathMiddlewares.Len() > 0 || auth.yaml.Len() > 0 || fugu.on || cfg.MaintenanceMode || cfg.RateLimit.on() || cfg.Upstream != "" {
		b.WriteString("  middlewares:\n")
		if needsRedirect {
			b.WriteString(fmt.Sprintf("    %s-redirect-ssl:\n", configName))
			b.WriteString("      redirectScheme:\n        scheme: https\n        permanent: true\n")
		}
		b.WriteString(auth.yaml.String())
		auth.writeAsk(&b)
		cfg.RateLimit.write(&b, configName)
		if cfg.Upstream != "" {
			fmt.Fprintf(&b, "    %s_external:\n      headers:\n        customRequestHeaders:\n          %s: \"1\"\n", configName, externalHeader)
		}
		if cfg.MaintenanceMode {
			b.WriteString(fmt.Sprintf("    %s_maintenance:\n      headers:\n        customRequestHeaders:\n          %s: maintenance\n", configName, PlaceholderStateHeader))
		}
		if secureMaintenance {
			fmt.Fprintf(&b, "    %s_maintenance_gate:\n      forwardAuth:\n        address: %q\n        trustForwardHeader: false\n        preserveLocationHeader: true\n        authRequestHeaders: [Cookie, Origin, Accept, %s]\n        authResponseHeaders: [Cookie, %s]\n",
				configName, strings.TrimRight(PlaceholderURL(), "/")+placeholder.MaintenanceGatePath+url.PathEscape(cfg.ServiceName),
				placeholder.MaintenanceLinkHeader, placeholder.MaintenanceLinkHeader)
		}
		b.WriteString(pathMiddlewares.String())
		for _, port := range ports.ports {
			backends := fuguBackendLine("          ", backendHosts(cfg, containerHost), port)
			if cfg.Upstream != "" {
				backends = fuguUpstreamLine("          ", cfg.Upstream)
			}
			fugu.writeMiddleware(&b, ports.service(port), backends)
		}
	}

	// Service backend — MUST use the actual Docker container hostname
	b.WriteString("  services:\n")
	if auth.asks || cfg.RateLimit.on() {
		b.WriteString(fmt.Sprintf("    %s_page:\n      loadBalancer:\n        servers:\n%s", configName, pageServer()))
	}
	if secureMaintenance {
		fmt.Fprintf(&b, "    %s_maintenance_page:\n      loadBalancer:\n        %s\n        servers:\n%s", configName, maintenanceNote, pageServer())
	}
	// Only the service's own port, the first one, is known to answer its health check.
	for i, port := range ports.ports {
		fugu.writeService(&b, ports.service(port))
		b.WriteString(fmt.Sprintf("    %s:\n", ports.service(port)))
		b.WriteString("      loadBalancer:\n")
		if cfg.MaintenanceMode && !secureMaintenance {
			b.WriteString("        " + maintenanceNote + "\n")
			b.WriteString("        servers:\n" + pageServer())
			// SyncPreviews reads these back when maintenance ends.
			for _, h := range backendHosts(cfg, containerHost) {
				b.WriteString(fmt.Sprintf("        # paused: %s:%d\n", h, port))
			}
		} else if cfg.Upstream != "" {
			if upstreamHost(cfg.Upstream) != "" {
				b.WriteString("        passHostHeader: false\n")
			}
			// The single quotes keep it from being taken for a container, see serverURLLine.
			fmt.Fprintf(&b, "        servers:\n          - url: '%s'\n", cfg.Upstream)
		} else {
			if cfg.HealthCheckPath != "" && i == 0 {
				interval := cfg.HealthCheckInterval
				if interval <= 0 {
					interval = 15
				}
				timeout := cfg.HealthCheckTimeout
				if timeout <= 0 {
					timeout = 5
				}
				b.WriteString("        healthCheck:\n")
				b.WriteString(fmt.Sprintf("          path: \"%s\"\n", cfg.HealthCheckPath))
				b.WriteString(fmt.Sprintf("          interval: \"%ds\"\n", interval))
				b.WriteString(fmt.Sprintf("          timeout: \"%ds\"\n", timeout))
				// A redirect may lead to the public address, which answers 503 during maintenance.
				b.WriteString("          followRedirects: false\n")
			}
			b.WriteString("        servers:\n")
			for _, h := range backendHosts(cfg, containerHost) {
				b.WriteString(fmt.Sprintf("          - url: \"http://%s:%d\"\n", h, port))
			}
		}
	}

	// Replace in one step: a failed write must leave the route that was there working.
	return replaceFile(filepath.Join(dir, fmt.Sprintf("%s.yml", configName)), []byte(b.String()))
}

// externalHeader marks a request that an external service sends on.
const externalHeader = "X-Tako-External"

// once keeps a request that already came through an external service out of this one. Its address can
// lead back here, whatever the last check found, and the request would go round without an end.
func once(cfg RouteConfig, rule string) string {
	if cfg.Upstream == "" {
		return rule
	}
	return "(" + rule + ") && !HeaderRegexp(`" + externalHeader + "`, `.`)"
}

// upstreamHost is the name that a service outside Tako knows itself by, and empty for one that is only
// an IP address. That one gets the domain that the visitor asked for.
func upstreamHost(upstream string) string {
	u, err := url.Parse(upstream)
	if err != nil {
		return ""
	}
	if _, err := netip.ParseAddr(u.Hostname()); err == nil {
		return ""
	}
	return u.Host
}

// maintenanceNote marks a route file whose service is in maintenance.
const maintenanceNote = "# Maintenance mode active"

// pageServer is the placeholder page as a backend. The single quotes keep it from being taken for a
// container of the service, see serverURLLine.
func pageServer() string {
	return fmt.Sprintf("          - url: '%s'\n", PlaceholderURL())
}

const generatedFor = "# Auto-generated by Tako Agent for "

// routeOwner returns the service a route file was written for, or "" when it does not say.
func routeOwner(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	first, _, _ := strings.Cut(string(raw), "\n")
	owner, _ := strings.CutPrefix(first, generatedFor)
	if owner == first {
		return ""
	}
	return owner
}

// portServices hands out one Traefik service per port the domains use.
type portServices struct {
	cfg        RouteConfig
	configName string
	ports      []int // the service's own port first
}

func (s *portServices) service(port int) string {
	if port <= 0 || port == s.cfg.TargetPort {
		return s.configName
	}
	if !slices.Contains(s.ports, port) {
		s.ports = append(s.ports, port)
	}
	return fmt.Sprintf("%s-port%d", s.configName, port)
}

type portGroup struct {
	service string
	domains []string
}

func (s *portServices) split(domains []string) []portGroup {
	var out []portGroup
	for _, d := range domains {
		service := s.service(s.cfg.Hosts[d].Port)
		i := slices.IndexFunc(out, func(g portGroup) bool { return g.service == service })
		if i < 0 {
			i = len(out)
			out = append(out, portGroup{service: service})
		}
		out[i].domains = append(out[i].domains, d)
	}
	return out
}

func backendHosts(cfg RouteConfig, fallback string) []string {
	var hosts []string
	for _, h := range cfg.ContainerNames {
		if trimmed := strings.TrimSpace(h); trimmed != "" {
			hosts = append(hosts, trimmed)
		}
	}
	if len(hosts) == 0 {
		return []string{fallback}
	}
	return hosts
}

// RemoveDynamicConfig deletes the routing files written for a service.
func RemoveDynamicConfig(dir, serviceName string) error {
	if dir == "" || serviceName == "" {
		return nil
	}
	name := SanitizeName(serviceName)
	filePath := filepath.Join(dir, fmt.Sprintf("%s.yml", name))
	_ = os.Remove(filePath)

	// Preview and Compose configs are <name>-<suffix>.yml, but so is the main file of web-api for web.
	pattern := filepath.Join(dir, fmt.Sprintf("%s-*.yml", name))
	if matches, err := filepath.Glob(pattern); err == nil {
		for _, m := range matches {
			if SanitizeName(routeOwner(m)) == name {
				_ = os.Remove(m)
			}
		}
	}
	return nil
}

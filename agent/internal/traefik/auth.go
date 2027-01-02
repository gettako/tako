package traefik

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// DomainAuth maps a host to the "user:bcrypt" entries allowed in. A host with no users is open;
// hosts that are not listed (the sslip.io ones Tako adds) use the "*" entry.
type DomainAuth map[string][]string

var authUserEntry = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,64}:\$2[aby]\$[0-9]{2}\$[./A-Za-z0-9]{53}$`)

// UnmarshalJSON rejects entries Traefik could not use, so a bad payload never leaves a host open.
func (a *DomainAuth) UnmarshalJSON(b []byte) error {
	var m map[string][]string
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	for host, users := range m {
		for _, u := range users {
			if !authUserEntry.MatchString(u) {
				return fmt.Errorf("invalid basic auth entry for %s", host)
			}
		}
	}
	*a = m
	return nil
}

func (a DomainAuth) users(host string) []string {
	if u, ok := a[host]; ok {
		return u
	}
	return a["*"]
}

// authGroups hands out one basicAuth middleware per distinct set of users.
type authGroups struct {
	auth       DomainAuth
	configName string
	names      map[string]string
	yaml       strings.Builder
	asks       bool // whether a router uses writeAsk
}

// middleware returns the name of the middleware protecting host, or "" for an open host.
func (g *authGroups) middleware(host string) string {
	users := g.auth.users(host)
	if len(users) == 0 {
		return ""
	}
	key := strings.Join(users, "\n")
	if name, ok := g.names[key]; ok {
		return name
	}
	name := fmt.Sprintf("%s-auth%d", g.configName, len(g.names))
	if g.names == nil {
		g.names = map[string]string{}
	}
	g.names[key] = name
	g.yaml.WriteString(fmt.Sprintf("    %s:\n      basicAuth:\n        removeHeader: true\n        users:\n", name))
	for _, u := range users {
		g.yaml.WriteString(fmt.Sprintf("          - \"%s\"\n", u))
	}
	return name
}

type hostGroup struct {
	suffix      string
	domains     []string
	middlewares []string
	locked      bool
}

// lockedRoute is one of the routers of a rule.
type lockedRoute struct {
	suffix, rule string
	middlewares  []string
	proxied      bool // see RateLimit.routes
}

// routes returns the routers for rule, whose middlewares start with a basicAuth one when it is
// locked. A request without credentials then gets a router of its own that answers with Tako's page.
// It cannot reach the service, so a 401 of the service itself is never replaced.
func (g *authGroups) routes(rule string, middlewares []string, locked bool) []lockedRoute {
	if !locked {
		return []lockedRoute{{rule: rule, middlewares: middlewares}}
	}
	g.asks = true
	const signedIn = "HeaderRegexp(`Authorization`, `(?i)^basic `)"
	ask := []string{g.configName + "_ask", g.configName + "_ask_page"}
	return []lockedRoute{
		{rule: "(" + rule + ") && " + signedIn, middlewares: middlewares},
		{suffix: "-ask", rule: "(" + rule + ") && !" + signedIn, middlewares: append(ask, middlewares...)},
	}
}

// writeAsk defines what the routers without credentials use. The browser has to be told to ask for
// them here: the page replaces the headers of the 401, and may be out of reach.
func (g *authGroups) writeAsk(b *strings.Builder) {
	if g.asks {
		fmt.Fprintf(b, "    %[1]s_ask:\n      headers:\n        customRequestHeaders:\n          %[2]s: password\n        customResponseHeaders:\n          WWW-Authenticate: 'Basic realm=\"traefik\"'\n    %[1]s_ask_page:\n      errors:\n        status:\n          - \"401\"\n        service: %[1]s_page\n        query: /\n",
			g.configName, PlaceholderStateHeader)
	}
}

// split groups domains into one router each per middleware, open hosts keeping the plain name.
func (g *authGroups) split(domains, middlewares []string) []hostGroup {
	var out []hostGroup
	index := map[string]int{}
	for _, d := range domains {
		mw := g.middleware(d)
		i, ok := index[mw]
		if !ok {
			i = len(out)
			index[mw] = i
			hg := hostGroup{middlewares: middlewares}
			if mw != "" {
				hg.locked = true
				hg.suffix = strings.TrimPrefix(mw, g.configName)
				hg.middlewares = append([]string{mw}, middlewares...)
			}
			out = append(out, hg)
		}
		out[i].domains = append(out[i].domains, d)
	}
	return out
}

var (
	previewSuffix = regexp.MustCompile(`^[A-Za-z0-9]{8}\.yml$`)
	ruleHost      = regexp.MustCompile("Host\\(`([^`]+)`\\)")
	pausedServer  = regexp.MustCompile(`^\s*# paused: (\S+):(\d+)$`)
)

// SyncPreviews rewrites the per-commit preview files of serviceName, whose hostnames only the
// node knows, so they ask for the same credentials as the service and follow its maintenance mode and rate limit.
func SyncPreviews(dir, serviceName string, auth DomainAuth, maintenance bool, limit RateLimit) error {
	protection, err := readProtection(dir)
	if err != nil {
		return err
	}
	name := SanitizeName(serviceName)
	paths, _ := filepath.Glob(filepath.Join(dir, name+"-*.yml"))
	for _, path := range paths {
		base := filepath.Base(path)
		if !previewSuffix.MatchString(strings.TrimPrefix(base, name+"-")) {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		content := string(raw)
		// "app-deadbeef.yml" can also be the canonical file of a service with that name.
		if !strings.HasPrefix(content, generatedFor+serviceName+"\n") {
			continue
		}
		if len(auth) == 0 && !strings.Contains(content, "basicAuth:") && !limit.on() && !strings.Contains(content, "rateLimit:") && maintenance == strings.Contains(content, maintenanceNote) &&
			routeMarker(content) == protection.marker(serviceName) {
			continue
		}
		cfg := RouteConfig{
			ServiceName:     serviceName,
			ConfigName:      strings.TrimSuffix(base, ".yml"),
			Priority:        PreviewPriority,
			Auth:            auth,
			MaintenanceMode: maintenance,
			RateLimit:       limit,
		}
		seen := map[string]bool{}
		for _, m := range ruleHost.FindAllStringSubmatch(content, -1) {
			if !seen[m[1]] {
				seen[m[1]] = true
				cfg.Domains = append(cfg.Domains, m[1])
			}
		}
		for _, l := range strings.Split(content, "\n") {
			if m := pausedServer.FindStringSubmatch(l); m != nil {
				cfg.ContainerNames = append(cfg.ContainerNames, m[1])
				_, _ = fmt.Sscan(m[2], &cfg.TargetPort)
			} else if m := serverURLLine.FindStringSubmatch(l); m != nil {
				cfg.ContainerNames = append(cfg.ContainerNames, m[2])
				_, _ = fmt.Sscan(m[3], &cfg.TargetPort)
			}
		}
		if len(cfg.Domains) == 0 || cfg.TargetPort <= 0 {
			return fmt.Errorf("preview route %s is unreadable", base)
		}
		if err := WriteDynamicConfig(dir, cfg); err != nil {
			return err
		}
	}
	return nil
}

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
// node knows, so they ask for the same credentials as the service and follow its maintenance mode.
func SyncPreviews(dir, serviceName string, auth DomainAuth, maintenance bool) error {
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
		if len(auth) == 0 && !strings.Contains(content, "basicAuth:") && maintenance == strings.Contains(content, "servers: []") &&
			routeMarker(content) == protection.marker(serviceName) {
			continue
		}
		cfg := RouteConfig{
			ServiceName:     serviceName,
			ConfigName:      strings.TrimSuffix(base, ".yml"),
			Priority:        PreviewPriority,
			Auth:            auth,
			MaintenanceMode: maintenance,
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

package orchestrator

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The status pages of Tako Pro. It serves them itself; this only sends their domains there.

// StatusPagesFile is the file in Traefik's folder with the routes of the status pages.
const StatusPagesFile = "tako-status-pages.yml"

const statusPagesDir = "/etc/tako/traefik/dynamic"

var statusPageDomain = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`)

// serviceState returns what the health history last saw of a service, or "" when nothing is known.
func (o *Orchestrator) serviceState(id string) string {
	o.health.mu.Lock()
	defer o.health.mu.Unlock()
	return o.health.last[id].State
}

// IsDomainTaken reports whether the console or a service has the domain.
func (o *Orchestrator) IsDomainTaken(ctx context.Context, domain string) (bool, error) {
	if domain == o.consoleDomain(ctx) {
		return true, nil
	}
	var n int
	err := o.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM service_domains WHERE domain = ?", domain).Scan(&n)
	return n > 0, err
}

// syncStatusPages makes the routes match the domains. A service or the console that got the same
// domain later wins.
func (o *Orchestrator) syncStatusPages(ctx context.Context, domains []string) error {
	var free []string
	for _, domain := range domains {
		taken, err := o.IsDomainTaken(ctx, domain)
		if err != nil {
			return err
		}
		if !taken && statusPageDomain.MatchString(domain) {
			free = append(free, domain)
		}
	}
	slices.Sort(free)
	file := filepath.Join(firstNonEmpty(o.takoPro.routes, statusPagesDir), StatusPagesFile)
	if len(free) == 0 {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	want := []byte(statusPagesConfig(free))
	if have, err := os.ReadFile(file); err == nil && bytes.Equal(have, want) {
		return nil
	}
	err := os.WriteFile(file, want, 0o644)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // there is no Traefik here, and the console says so when a page is saved
	}
	return err
}

func statusPagesConfig(domains []string) string {
	hosts := make([]string, len(domains))
	for i, domain := range domains {
		hosts[i] = "Host(`" + domain + "`)"
	}
	// One certificate for each domain: one that points elsewhere must not hold up the others.
	var secure strings.Builder
	for i, host := range hosts {
		fmt.Fprintf(&secure, `    tako-status-page-%d:
      rule: "%s"
      entryPoints:
        - websecure
      priority: 100
      tls:
        certResolver: letsencrypt
      service: tako-status-pages
`, i, host)
	}
	return `# The status pages of Tako Pro. Tako writes this file.
http:
  routers:
` + secure.String() + fmt.Sprintf(`    tako-status-pages-redirect:
      rule: "%s"
      entryPoints:
        - web
      priority: 100
      middlewares:
        - tako-status-pages-https
      service: tako-status-pages
  middlewares:
    tako-status-pages-https:
      redirectScheme:
        scheme: https
        permanent: true
  services:
    tako-status-pages:
      loadBalancer:
        servers:
          - url: "http://%s:8491"
`, strings.Join(hosts, " || "), takoProName)
}

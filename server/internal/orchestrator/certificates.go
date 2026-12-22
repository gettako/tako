package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
)

// Certificate states, from the certificate Traefik actually serves.
const (
	CertValid       = "valid"
	CertExpiring    = "expiring"     // 14 days or less, and past the point of renewal
	CertRenewalLate = "renewal_late" // Traefik should have renewed it by now
	CertExpired     = "expired"
	CertDefault     = "default"  // Traefik's self-signed fallback: none was issued
	CertMismatch    = "mismatch" // issued to another name
	CertUnchecked   = "unchecked"
)

const (
	certExpiringWithin = 14 * 24 * time.Hour
	certRecheckAfter   = 6 * time.Hour
	certBatch          = 50
)

// DomainCertificate is the certificate served for a domain at the last check.
type DomainCertificate struct {
	Status    string `json:"status"`
	Issuer    string `json:"issuer,omitempty"`
	ExpiresAt string `json:"expiresAt,omitempty"`
	DaysLeft  int    `json:"daysLeft"`
	Error     string `json:"error,omitempty"`
	CheckedAt string `json:"checkedAt"`
}

type certificateRow struct {
	domain, serviceID, serviceName             string
	nodeID, ingress                            string
	issuer, notBefore, notAfter, problem, fail string
	checkedAt, notified, told                  string
}

// certificate works out the state at now, so an old check still counts down.
func (r certificateRow) certificate(now time.Time) DomainCertificate {
	c := DomainCertificate{Status: CertUnchecked, Issuer: r.issuer, ExpiresAt: r.notAfter, Error: r.fail, CheckedAt: r.checkedAt}
	from, errFrom := time.Parse(time.RFC3339, r.notBefore)
	until, errUntil := time.Parse(time.RFC3339, r.notAfter)
	if errFrom != nil || errUntil != nil {
		return c
	}
	left := until.Sub(now)
	c.DaysLeft = max(0, int(left/(24*time.Hour)))
	// Traefik renews with about a third of the lifetime left. Measuring against the lifetime keeps
	// short-lived certificates from always looking close to expiry.
	late := left < until.Sub(from)*3/10
	switch {
	case r.problem != "":
		c.Status = r.problem
	case left <= 0:
		c.Status = CertExpired
	case late && left <= certExpiringWithin:
		c.Status = CertExpiring
	case late:
		c.Status = CertRenewalLate
	case r.fail == "":
		c.Status = CertValid
	}
	return c
}

// IsWildcardDNSHost reports whether host is on a public wildcard DNS service. The agent routes
// those over plain HTTP whatever the domain's TLS setting says.
func IsWildcardDNSHost(host string) bool {
	return strings.HasSuffix(host, ".sslip.io") || strings.HasSuffix(host, ".nip.io") || strings.HasSuffix(host, ".xip.io")
}

// certificateRows lists every domain that should have a certificate, checked or not.
func (o *Orchestrator) certificateRows(ctx context.Context) ([]certificateRow, error) {
	rows, err := o.db.QueryContext(ctx, `
		SELECT d.domain, d.service_id, s.name, s.node_id, n.ingress_status,
			COALESCE(c.issuer, ''), COALESCE(c.not_before, ''), COALESCE(c.not_after, ''),
			COALESCE(c.problem, ''), COALESCE(c.error, ''), COALESCE(c.checked_at, ''), COALESCE(c.notified, ''), COALESCE(c.told, '')
		FROM service_domains d
		JOIN services s ON s.id = d.service_id
		JOIN nodes n ON n.id = s.node_id
		LEFT JOIN domain_certificates c ON c.domain = d.domain AND c.service_id = d.service_id
		WHERE d.ssl = 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []certificateRow
	for rows.Next() {
		var r certificateRow
		if err := rows.Scan(&r.domain, &r.serviceID, &r.serviceName, &r.nodeID, &r.ingress, &r.issuer, &r.notBefore, &r.notAfter,
			&r.problem, &r.fail, &r.checkedAt, &r.notified, &r.told); err != nil {
			return nil, err
		}
		if IsWildcardDNSHost(r.domain) || strings.HasPrefix(r.domain, "*.") {
			continue
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DomainCertificates returns the certificate state of every checked domain by name.
func (o *Orchestrator) DomainCertificates(ctx context.Context) map[string]DomainCertificate {
	out := map[string]DomainCertificate{}
	rows, err := o.certificateRows(ctx)
	if err != nil {
		return out
	}
	for _, r := range rows {
		if r.checkedAt != "" {
			out[r.domain] = r.certificate(time.Now())
		}
	}
	return out
}

// StartCertificateWatcher checks served certificates in the background and alerts when one is about
// to expire.
func (o *Orchestrator) StartCertificateWatcher(ctx context.Context, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				o.checkCertificates(ctx, time.Now())
				o.notifyCertificates(ctx, time.Now())
			}
		}
	}()
}

// checkCertificates asks the connected nodes about domains that are due: healthy ones every few
// hours, the rest every time.
func (o *Orchestrator) checkCertificates(ctx context.Context, now time.Time) {
	rows, err := o.certificateRows(ctx)
	if err != nil {
		log.Printf("[orchestrator] certificate check: %v", err)
		return
	}
	due := map[string][]certificateRow{}
	for _, r := range rows {
		last, err := time.Parse(time.RFC3339, r.checkedAt)
		if err == nil && r.certificate(now).Status == CertValid && now.Sub(last) < certRecheckAfter {
			continue
		}
		// A node that is away, or has no Traefik, cannot answer. The last answer stands.
		if o.GetAgentSession(r.nodeID) == nil || r.ingress == "disabled" {
			continue
		}
		due[r.nodeID] = append(due[r.nodeID], r)
	}
	for nodeID, list := range due {
		for len(list) > 0 {
			n := min(certBatch, len(list))
			o.checkNodeCertificates(ctx, nodeID, list[:n])
			list = list[n:]
		}
	}
}

func (o *Orchestrator) checkNodeCertificates(ctx context.Context, nodeID string, list []certificateRow) {
	domains := make([]string, len(list))
	for i, r := range list {
		domains[i] = r.domain
	}
	payload, _ := json.Marshal(domains)
	msg, err := o.DispatchContainerActionWithResult(ctx, nodeID, "", "certificate-check:"+string(payload), 90*time.Second)
	fail := ""
	type answer struct {
		Domain    string    `json:"domain"`
		Issuer    string    `json:"issuer"`
		NotBefore time.Time `json:"notBefore"`
		NotAfter  time.Time `json:"notAfter"`
		Problem   string    `json:"problem"`
		Error     string    `json:"error"`
	}
	var answers []answer
	switch {
	case err != nil && strings.HasPrefix(err.Error(), "unsupported action"):
		fail = "the node's agent is too old for this check, update the node first"
	case err != nil:
		fail = err.Error()
	case json.Unmarshal([]byte(msg), &answers) != nil:
		fail = "the agent sent an unreadable answer"
	}
	byDomain := map[string]answer{}
	for _, a := range answers {
		byDomain[a.Domain] = a
	}

	checkedAt := time.Now().UTC().Format(time.RFC3339)
	for _, r := range list {
		a, ok := byDomain[r.domain]
		if ok && a.Error == "" {
			r.issuer, r.problem, r.fail = a.Issuer, a.Problem, ""
			r.notBefore, r.notAfter = a.NotBefore.UTC().Format(time.RFC3339), a.NotAfter.UTC().Format(time.RFC3339)
		} else if ok {
			r.fail = a.Error
		} else {
			r.fail = fail
		}
		if _, err := o.db.ExecContext(ctx, `
			INSERT INTO domain_certificates (domain, service_id, issuer, not_before, not_after, problem, error, checked_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(domain) DO UPDATE SET service_id = excluded.service_id, issuer = excluded.issuer,
				not_before = excluded.not_before, not_after = excluded.not_after, problem = excluded.problem,
				error = excluded.error, checked_at = excluded.checked_at`,
			r.domain, r.serviceID, r.issuer, r.notBefore, r.notAfter, r.problem, r.fail, checkedAt); err != nil {
			log.Printf("[orchestrator] certificate check of %s: %v", r.domain, err)
		}
	}
}

// notifyCertificates alerts once when a certificate gets close to expiry and once when it expires.
// A channel that did not take it is tried again, the others are not.
func (o *Orchestrator) notifyCertificates(ctx context.Context, now time.Time) {
	rows, err := o.certificateRows(ctx)
	if err != nil {
		log.Printf("[orchestrator] certificate alerts: %v", err)
		return
	}
	for _, r := range rows {
		c := r.certificate(now)
		state := ""
		var title string
		switch c.Status {
		case CertExpiring:
			state, title = c.Status, fmt.Sprintf("Certificate for %s expires in %d days", r.domain, c.DaysLeft)
		case CertExpired:
			state, title = c.Status, fmt.Sprintf("Certificate for %s has expired", r.domain)
		case CertUnchecked:
			continue
		}
		var told []string
		if state != "" {
			if state == r.notified && r.told != "" {
				told = strings.Split(r.told, ",")
			}
			body := fmt.Sprintf("Service: %s\nIssuer: %s\nExpires: %s\nTraefik has not renewed it.", r.serviceName, c.Issuer, c.ExpiresAt)
			took, _, err := o.SendAlert(ctx, now, title, body, func(channel string) bool { return !slices.Contains(told, channel) })
			if err != nil {
				log.Printf("[orchestrator] certificate alert for %s: %v", r.domain, err)
				continue
			}
			if len(took) == 0 {
				continue
			}
			told = append(told, took...)
		} else if r.notified == "" {
			continue
		}
		if _, err := o.db.ExecContext(ctx, "UPDATE domain_certificates SET notified = ?, told = ? WHERE domain = ?", state, strings.Join(told, ","), r.domain); err != nil {
			log.Printf("[orchestrator] could not record the certificate alert for %s: %v", r.domain, err)
		}
	}
}

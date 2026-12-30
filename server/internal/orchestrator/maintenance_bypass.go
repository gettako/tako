package orchestrator

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
)

const maintenanceBypassLifetime = 6 * time.Hour

var ErrMaintenanceBypassUnavailable = errors.New("maintenance preview needs a running service in maintenance with an HTTPS domain")

type MaintenanceBypass struct {
	ID        string    `json:"id"`
	Domain    string    `json:"domain"`
	ExpiresAt time.Time `json:"expiresAt"`
	URL       string    `json:"url,omitempty"`
}

func (o *Orchestrator) MaintenanceBypasses(ctx context.Context, service string) ([]MaintenanceBypass, error) {
	rows, err := o.db.QueryContext(ctx, `SELECT l.id, d.domain, l.expires_at
		FROM maintenance_bypass_links l JOIN service_domains d ON d.id = l.domain_id
		WHERE l.service_id = ? AND l.expires_at > ? AND d.ssl <> 0 ORDER BY l.expires_at DESC`, service, time.Now().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	links := []MaintenanceBypass{}
	for rows.Next() {
		var link MaintenanceBypass
		var expires int64
		if err := rows.Scan(&link.ID, &link.Domain, &expires); err != nil {
			return nil, err
		}
		link.ExpiresAt = time.Unix(expires, 0).UTC()
		links = append(links, link)
	}
	return links, rows.Err()
}

func (o *Orchestrator) CreateMaintenanceBypass(ctx context.Context, srv db.Service, domainID string) (MaintenanceBypass, error) {
	var link MaintenanceBypass
	if srv.MaintenanceMode == 0 || srv.Status == "stopped" || srv.Type == "database" {
		return link, ErrMaintenanceBypassUnavailable
	}
	domains, err := o.queries.ListServiceDomains(ctx, srv.ID)
	if err != nil {
		return link, err
	}
	var domain db.ServiceDomain
	for _, d := range domains {
		if d.ID == domainID && d.Ssl != 0 && WhyNoCertificate(d.Domain) == "" && !IsWildcardDNSHost(d.Domain) {
			domain = d
			break
		}
	}
	if domain.ID == "" {
		return link, ErrMaintenanceBypassUnavailable
	}
	if err := security.CheckKey(); err != nil {
		return link, err
	}
	if err := o.requireAgentAction(ctx, srv.NodeID, "maintenance-bypass-path-probe", "offer a maintenance preview"); err != nil {
		return link, err
	}
	if err := o.SyncServiceRoutes(ctx, srv.ID); err != nil {
		return link, err
	}
	now := time.Now()
	if _, err := o.db.ExecContext(ctx, "DELETE FROM maintenance_bypass_links WHERE service_id = ? AND expires_at <= ?", srv.ID, now.Unix()); err != nil {
		return link, err
	}
	link = MaintenanceBypass{
		ID: randomHex(16), Domain: strings.ToLower(domain.Domain),
		ExpiresAt: now.Add(maintenanceBypassLifetime).Truncate(time.Second).UTC(),
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return MaintenanceBypass{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(random)
	result, err := o.db.ExecContext(ctx, `INSERT INTO maintenance_bypass_links (id, service_id, domain_id, expires_at, token_hash)
		SELECT ?, s.id, d.id, ?, ? FROM services s JOIN service_domains d ON d.service_id = s.id
		WHERE s.id = ? AND s.maintenance_mode <> 0 AND s.status <> 'stopped'
		AND s.node_id = ? AND d.id = ? AND d.domain = ? AND d.ssl <> 0`,
		link.ID, link.ExpiresAt.Unix(), maintenanceTokenHash(token), srv.ID, srv.NodeID, domain.ID, domain.Domain)
	if err != nil {
		return MaintenanceBypass{}, err
	}
	added, err := result.RowsAffected()
	if err != nil {
		return MaintenanceBypass{}, err
	}
	if added == 0 {
		return MaintenanceBypass{}, ErrMaintenanceBypassUnavailable
	}
	if err := o.auditMaintenanceBypass(ctx, "create_maintenance_bypass", srv.ID, srv.Name, link.ID, link.Domain); err != nil {
		_, cleanupErr := o.db.ExecContext(context.WithoutCancel(ctx), "DELETE FROM maintenance_bypass_links WHERE id = ?", link.ID)
		return MaintenanceBypass{}, errors.Join(err, cleanupErr)
	}
	entry := url.URL{Scheme: "https", Host: link.Domain}
	if route, ok := pathRouteOf(domain, IsCompose(srv) || strings.TrimSpace(srv.ComposeFile) != ""); ok {
		entry.Path = strings.TrimRight(route.Path, "/")
	}
	entry.Path += "/.tako/bypass"
	entry.Fragment = token
	link.URL = entry.String()
	return link, nil
}

func (o *Orchestrator) RevokeMaintenanceBypass(ctx context.Context, srv db.Service, link string) error {
	var domainID string
	if err := o.db.QueryRowContext(ctx, "DELETE FROM maintenance_bypass_links WHERE service_id = ? AND id = ? RETURNING domain_id", srv.ID, link).Scan(&domainID); err != nil {
		return err
	}
	var domain string
	if err := o.db.QueryRowContext(ctx, "SELECT domain FROM service_domains WHERE id = ?", domainID).Scan(&domain); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return o.auditMaintenanceBypass(ctx, "revoke_maintenance_bypass", srv.ID, srv.Name, link, domain)
}

func maintenanceTokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// CheckMaintenanceBypass takes the token of a link when it is redeemed, and the signed cookie after
// that. Links of before token_hash carry a signature too.
func (o *Orchestrator) CheckMaintenanceBypass(ctx context.Context, node, slug, host, token string, redeem bool) (cookie string, expires int64, err error) {
	id, _, signed := strings.Cut(token, ".")
	column, value := "id", id
	if !signed {
		if !redeem {
			return "", 0, nil
		}
		column, value = "token_hash", maintenanceTokenHash(token)
	}
	var service, name string
	err = o.db.QueryRowContext(ctx, `SELECT l.id, l.service_id, s.name, l.expires_at
		FROM maintenance_bypass_links l JOIN services s ON s.id = l.service_id
		JOIN service_domains d ON d.id = l.domain_id AND d.service_id = s.id
		WHERE l.`+column+` = ? AND s.node_id = ? AND s.slug = ? AND lower(d.domain) = ? AND d.ssl <> 0
		AND s.maintenance_mode <> 0 AND s.status <> 'stopped' AND l.expires_at > ?`,
		value, node, slug, host, time.Now().Unix()).Scan(&id, &service, &name, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, nil
	}
	if err != nil {
		return "", 0, err
	}
	kind := "cookie"
	if redeem {
		kind = "link"
	}
	if signed && !security.VerifyMaintenanceAccess(kind, token, service, host) {
		return "", 0, nil
	}
	if redeem {
		ctx = WithAuditActor(ctx, AuditActor{ID: "anonymous", Name: "Maintenance link holder"})
		if err := o.auditMaintenanceBypass(ctx, "use_maintenance_bypass", service, name, id, host); err != nil {
			return "", 0, err
		}
	}
	return security.SignMaintenanceAccess("cookie", id, service, host), expires, nil
}

func (o *Orchestrator) auditMaintenanceBypass(ctx context.Context, action, service, name, link, domain string) error {
	_, err := o.RecordAudit(ctx, AuditLogInput{
		Action: action, TargetType: "service", TargetID: service, TargetName: name,
		Metadata: map[string]any{"linkId": link, "domain": domain},
	})
	if err != nil {
		return fmt.Errorf("recording maintenance access: %w", err)
	}
	return nil
}

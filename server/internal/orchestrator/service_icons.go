package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"gettako.dev/tako/internal/favicon"
	"gettako.dev/tako/internal/store/db"
)

// Sources of a service icon. An upload wins over the favicon.
const (
	IconUpload  = "upload"
	IconFavicon = "favicon"
)

// ErrNoIconDomain is returned for a service that has no domain to take a favicon from.
var ErrNoIconDomain = errors.New("the service has no domain to take a favicon from")

// iconAttempts are the waits before each automatic try. A route takes a moment to load after a
// deploy or a domain change, and a new certificate a little longer.
var iconAttempts = []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute}

// fetchFavicon is replaced in tests, which cannot serve from a public address.
var fetchFavicon = func(ctx context.Context, url string) ([]byte, string, error) {
	return favicon.Fetch(ctx, favicon.NewClient(), url)
}

// iconPage returns the primary domain of a service and the page its favicon is taken from.
func (o *Orchestrator) iconPage(ctx context.Context, serviceID string) (domain, page string, err error) {
	domains, err := o.queries.ListServiceDomains(ctx, serviceID)
	if err != nil {
		return "", "", err
	}
	var primary *db.ServiceDomain
	for i, d := range domains {
		if strings.Contains(d.Domain, "*") || strings.TrimSpace(d.Domain) == "" {
			continue
		}
		if primary == nil || (d.IsPrimary != 0 && primary.IsPrimary == 0) {
			primary = &domains[i]
		}
	}
	if primary == nil {
		return "", "", ErrNoIconDomain
	}
	scheme := "http"
	if primary.Ssl != 0 {
		scheme = "https"
	}
	return primary.Domain, scheme + "://" + primary.Domain + "/" + strings.TrimPrefix(primary.Path, "/"), nil
}

// RefreshServiceIcon fetches the favicon of the service's primary domain and stores it. When that
// fails the stored one stays, unless it belongs to another domain.
func (o *Orchestrator) RefreshServiceIcon(ctx context.Context, serviceID string) error {
	domain, page, err := o.iconPage(ctx, serviceID)
	if err != nil && !errors.Is(err, ErrNoIconDomain) {
		return err
	}
	if _, dbErr := o.db.ExecContext(ctx, "DELETE FROM service_icons WHERE service_id = ? AND source = ? AND domain != ?", serviceID, IconFavicon, domain); dbErr != nil {
		return dbErr
	}
	if err != nil {
		return err
	}
	data, contentType, err := fetchFavicon(ctx, page)
	if err != nil {
		return fmt.Errorf("no icon from %s: %w", domain, err)
	}
	if now, _, err := o.iconPage(ctx, serviceID); err != nil || now != domain {
		return errors.New("the primary domain changed meanwhile")
	}
	return o.SaveServiceIcon(ctx, serviceID, IconFavicon, domain, contentType, data)
}

// SaveServiceIcon stores the icon of one source, replacing the one it had.
func (o *Orchestrator) SaveServiceIcon(ctx context.Context, serviceID, source, domain, contentType string, data []byte) error {
	_, err := o.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO service_icons (service_id, source, domain, content_type, data, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`, serviceID, source, domain, contentType, data, time.Now().UnixMilli())
	return err
}

// refreshIconSoon fetches the favicon in the background, trying a few times and then giving up.
func (o *Orchestrator) refreshIconSoon(serviceID string) {
	go func() {
		var err error
		for _, wait := range iconAttempts {
			time.Sleep(wait)
			if err = o.RefreshServiceIcon(context.Background(), serviceID); err == nil || errors.Is(err, ErrNoIconDomain) {
				return
			}
		}
		log.Printf("[orchestrator] favicon of service %s: %v", serviceID, err)
	}()
}

// refreshIconIfDomainChanged is called whenever routes are pushed, which follows every change of
// a running service's domains.
func (o *Orchestrator) refreshIconIfDomainChanged(ctx context.Context, serviceID string) {
	domain, _, err := o.iconPage(ctx, serviceID)
	if err != nil && !errors.Is(err, ErrNoIconDomain) {
		return
	}
	var stored string
	_ = o.db.QueryRowContext(ctx, "SELECT domain FROM service_icons WHERE service_id = ? AND source = ?", serviceID, IconFavicon).Scan(&stored)
	if stored != domain {
		o.refreshIconSoon(serviceID)
	}
}

// ServiceIcon says where a service's icon is served from.
type ServiceIcon struct {
	URL      string `json:"url"`
	Uploaded bool   `json:"uploaded"`
}

// ServiceIcons returns the icon in use for every service that has one.
func (o *Orchestrator) ServiceIcons(ctx context.Context) map[string]*ServiceIcon {
	out := map[string]*ServiceIcon{}
	// 'favicon' sorts before 'upload', so the upload overwrites it.
	rows, err := o.db.QueryContext(ctx, "SELECT service_id, source, updated_at FROM service_icons ORDER BY source")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, source string
		var version int64
		if rows.Scan(&id, &source, &version) == nil {
			out[id] = &ServiceIcon{
				// The version changes with the image, so browsers can keep it.
				URL:      fmt.Sprintf("/api/v1/services/%s/icon?v=%d", id, version),
				Uploaded: source == IconUpload,
			}
		}
	}
	return out
}

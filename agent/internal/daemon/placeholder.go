package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"gettako.dev/tako/agent/internal/placeholder"
	"gettako.dev/tako/agent/internal/traefik"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// SyncPlaceholdersActionPrefix identifies a ContainerAction payload that replaces the node's
// placeholder routes: the domains attached to services on this node, whether or not they are
// being served right now.
const SyncPlaceholdersActionPrefix = "sync-placeholders:"

type placeholderSyncPayload struct {
	Domains []string `json:"domains"`
	// Stopped are the domains whose service was stopped by an operator; the rest have nothing
	// deployed.
	Stopped []string `json:"stopped,omitempty"`
	// Deploying are the domains whose service is being deployed for the first time.
	Deploying []string `json:"deploying,omitempty"`
	// Branding shows the small Tako credit on the page. Absent means keep the current setting.
	Branding *bool `json:"branding,omitempty"`
}

// placeholderAddr is where the placeholder page listens inside the agent container.
func placeholderAddr() string {
	if v := strings.TrimSpace(os.Getenv("TAKO_PLACEHOLDER_ADDR")); v != "" {
		return v
	}
	return ":8088"
}

// applyPlaceholderSync decodes a sync-placeholders payload and rewrites the placeholder routes.
func applyPlaceholderSync(page *placeholder.Page, dynamicDir, backend, action string) error {
	var payload placeholderSyncPayload
	if err := json.Unmarshal([]byte(strings.TrimPrefix(action, SyncPlaceholdersActionPrefix)), &payload); err != nil {
		return fmt.Errorf("invalid sync-placeholders payload: %w", err)
	}
	if payload.Branding != nil && page != nil {
		page.SetBranding(*payload.Branding)
	}
	states := map[string]string{}
	for state, domains := range map[string][]string{"stopped": payload.Stopped, "deploying": payload.Deploying} {
		for _, d := range domains {
			states[strings.ToLower(strings.TrimSpace(d))] = state
		}
	}
	return traefik.WritePlaceholderConfig(dynamicDir, payload.Domains, states, backend)
}

// servePlaceholder runs the placeholder page until ctx ends.
func (d *Daemon) servePlaceholder(ctx context.Context) {
	srv := &http.Server{
		Addr:              placeholderAddr(),
		Handler:           d.placeholder.WithMaintenanceAccess(d.checkMaintenanceBypass),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("[tako-agent] placeholder page stopped: %v", err)
	}
}

func (d *Daemon) checkMaintenanceBypass(ctx context.Context, service, host, credential string, redeem bool) (string, time.Time, error) {
	resp, err := d.grpcCli.AgentClient().CheckMaintenanceBypass(ctx, &takov1.MaintenanceBypassRequest{
		ServiceSlug: service, Host: host, Credential: credential, Redeem: redeem,
	})
	if err != nil || resp.GetCookie() == "" {
		return "", time.Time{}, err
	}
	return resp.GetCookie(), time.Unix(resp.GetExpiresAt(), 0), nil
}

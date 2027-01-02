package orchestrator

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
)

// CloudflareSettingKey stores the networks of Cloudflare that Traefik and Fugu trust on every node:
// {"networks": [...]}. They are those of the day an admin turned it on, because other ones restart
// Traefik. The list is empty once it was turned off.
const CloudflareSettingKey = "behind_cloudflare"

// CloudflareNetworks also says whether an admin ever chose.
func (o *Orchestrator) CloudflareNetworks(ctx context.Context) (networks []string, chosen bool, err error) {
	setting, err := o.queries.GetSetting(ctx, CloudflareSettingKey)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var v struct {
		Networks []string `json:"networks"`
	}
	if err := json.Unmarshal([]byte(setting.Value), &v); err != nil {
		return nil, false, fmt.Errorf("the stored Cloudflare setting is unreadable: %w", err)
	}
	return v.Networks, true, nil
}

// SyncRateLimits has a node write the routes of its services with a rate limit again. Those that an
// older agent wrote count a proxy as the visitor.
func (o *Orchestrator) SyncRateLimits(ctx context.Context, nodeID string) {
	services, err := o.queries.ListServicesByNode(ctx, nodeID)
	if err != nil {
		log.Printf("[orchestrator] rate limits of node %s: %v", nodeID, err)
		return
	}
	for _, srv := range services {
		limit, err := o.RateLimit(ctx, srv.ID)
		if err == nil && limit != (RateLimit{}) && o.routed(ctx, srv) {
			err = o.SyncServiceRoutes(ctx, srv.ID)
		}
		if err != nil {
			log.Printf("[orchestrator] rate limit of %s: %v", srv.Name, err)
		}
	}
}

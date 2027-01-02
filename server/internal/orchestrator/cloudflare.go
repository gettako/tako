package orchestrator

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"strings"
)

// CloudflareRanges are from https://www.cloudflare.com/ips/. The DNS of a domain behind its proxy
// says nothing about the node. After a change here, the console offers to bring it to the nodes.
var CloudflareRanges = func() (out []netip.Prefix) {
	for text := range strings.FieldsSeq(`
		173.245.48.0/20 103.21.244.0/22 103.22.200.0/22 103.31.4.0/22 141.101.64.0/18 108.162.192.0/18
		190.93.240.0/20 188.114.96.0/20 197.234.240.0/22 198.41.128.0/17 162.158.0.0/15 104.16.0.0/13
		104.24.0.0/14 172.64.0.0/13 131.0.72.0/22
		2400:cb00::/32 2606:4700::/32 2803:f800::/32 2405:b500::/32 2405:8100::/32 2a06:98c0::/29 2c0f:f248::/32`) {
		out = append(out, netip.MustParsePrefix(text))
	}
	return out
}()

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

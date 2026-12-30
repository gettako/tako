package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

// PlaceholderSyncPayload is sent to a node agent as "sync-placeholders:<json>". Domains is the
// complete list of domains attached to services on the node; the agent replaces its placeholder
// routes with it, so a domain that left the list loses its route.
type PlaceholderSyncPayload struct {
	Domains []string `json:"domains"`
	// Stopped are the domains whose every service was stopped by an operator, so the page can
	// say so instead of "nothing deployed".
	Stopped []string `json:"stopped"`
	// Deploying are the domains with a service that is being deployed for the first time.
	Deploying []string `json:"deploying"`
	// Branding shows the small Tako credit on the placeholder page.
	Branding bool `json:"branding"`
}

// firstDeploy is a service whose first deployment is running.
const firstDeploy = "first_deploy"

// PlaceholderSync works out what a node's placeholder routes should be right now. Every domain of
// every non-database service is included, running or not: the service's own route outranks the
// placeholder, so a live domain never shows it. The console's own domain is left out, and so is
// anything attached to a database.
func (o *Orchestrator) PlaceholderSync(ctx context.Context, nodeID string) (PlaceholderSyncPayload, error) {
	out := PlaceholderSyncPayload{Domains: []string{}, Stopped: []string{}, Deploying: []string{}, Branding: true}

	services, err := o.queries.ListServicesByNode(ctx, nodeID)
	if err != nil {
		return out, err
	}
	console := o.consoleDomain(ctx)
	node, nodeErr := o.queries.GetNodeByID(ctx, nodeID)
	nodeIP := ""
	if nodeErr == nil {
		nodeIP = strings.Split(firstNonEmpty(node.PublicIp, node.IpAddress), ":")[0]
	}

	seen := map[string]bool{}
	running := map[string]bool{} // a domain with any service that is not stopped is not "stopped"
	stopped := map[string]bool{}
	deploying := map[string]bool{}
	add := func(d, status string) {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" || d == console {
			return
		}
		switch status {
		case "stopped":
			stopped[d] = true
		case firstDeploy:
			running[d], deploying[d] = true, true
		default:
			running[d] = true
		}
		if seen[d] {
			return
		}
		seen[d] = true
		out.Domains = append(out.Domains, d)
	}
	for _, srv := range services {
		if srv.Type == "database" {
			continue
		}
		status := srv.Status
		if status == StatusNotDeployed {
			if waits, err := o.AwaitsFirstDeploy(ctx, srv); err != nil {
				return out, err
			} else if !waits {
				status = firstDeploy
			}
		}
		domains, _ := o.queries.ListServiceDomains(ctx, srv.ID)
		for _, d := range domains {
			add(d.Domain, status)
		}
		if nodeIP != "" {
			add(fmt.Sprintf("%s-%s.sslip.io", srv.Slug, strings.ReplaceAll(nodeIP, ".", "-")), status)
		}
	}
	for _, d := range out.Domains {
		if stopped[d] && !running[d] {
			out.Stopped = append(out.Stopped, d)
		}
		if deploying[d] {
			out.Deploying = append(out.Deploying, d)
		}
	}

	out.Branding = o.pageBranding(ctx)
	return out, nil
}

// pageBranding reports whether the pages for visitors, of Tako and of Fugu, name them.
func (o *Orchestrator) pageBranding(ctx context.Context) bool {
	row, err := o.queries.GetSetting(ctx, "platform_settings")
	if err != nil {
		return true
	}
	var cfg struct {
		PlaceholderBranding *bool `json:"placeholderBranding"`
	}
	if json.Unmarshal([]byte(row.Value), &cfg) != nil || cfg.PlaceholderBranding == nil {
		return true
	}
	return *cfg.PlaceholderBranding
}

func (o *Orchestrator) consoleDomain(ctx context.Context) string {
	row, err := o.queries.GetSetting(ctx, "domain_settings")
	if err != nil || row.Value == "" {
		return ""
	}
	var ds struct {
		Domain string `json:"domain"`
	}
	if json.Unmarshal([]byte(row.Value), &ds) != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(ds.Domain))
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

type placeholderSyncState struct {
	mu      sync.Mutex
	running bool
	pending bool
}

// EnablePlaceholderSync turns on pushing placeholder routes to agents. The server calls it at
// startup; it is off by default so code that builds an Orchestrator for a short-lived purpose
// does not start background work against its database.
func (o *Orchestrator) EnablePlaceholderSync() { o.placeholderOn.Store(true) }

// RequestPlaceholderSync makes the node's placeholder routes match the database. It returns at
// once. Requests that arrive while one is being sent are folded into a single follow-up that is
// computed after they arrive, so the last message a node receives always reflects the latest
// state and an older one never overtakes a newer one.
func (o *Orchestrator) RequestPlaceholderSync(nodeID string) {
	if nodeID == "" || !o.placeholderOn.Load() {
		return
	}
	v, _ := o.placeholderSyncs.LoadOrStore(nodeID, &placeholderSyncState{})
	st := v.(*placeholderSyncState)

	st.mu.Lock()
	st.pending = true
	if st.running {
		st.mu.Unlock()
		return
	}
	st.running = true
	st.mu.Unlock()

	go func() {
		// A closed task channel (an agent that just left) must not take the server down.
		defer func() { _ = recover() }()
		for {
			st.mu.Lock()
			if !st.pending {
				st.running = false
				st.mu.Unlock()
				return
			}
			st.pending = false
			st.mu.Unlock()

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			payload, err := o.PlaceholderSync(ctx, nodeID)
			if err == nil {
				if raw, mErr := json.Marshal(payload); mErr == nil {
					_ = o.DispatchContainerAction(ctx, nodeID, "tako-placeholder", "sync-placeholders:"+string(raw))
				}
			}
			cancel()
		}
	}()
}

// RequestPlaceholderSyncAll does the same for every node, for settings that apply cluster-wide.
func (o *Orchestrator) RequestPlaceholderSyncAll(ctx context.Context) {
	nodes, err := o.queries.ListNodes(ctx)
	if err != nil {
		return
	}
	for _, n := range nodes {
		o.RequestPlaceholderSync(n.ID)
	}
}

// RemoveServiceRoutes takes a service's own routes off its node, so its domains fall back to the
// placeholder while it is stopped. SyncServiceRoutes puts them back.
func (o *Orchestrator) RemoveServiceRoutes(ctx context.Context, serviceID string) error {
	srv, err := o.queries.GetServiceByID(ctx, serviceID)
	if err != nil {
		return fmt.Errorf("service not found: %w", err)
	}
	if srv.Type == "database" {
		return nil
	}
	return o.sendRoutes(ctx, srv, ServiceRouteSyncPayload{ServiceName: srv.Slug})
}

// HasLiveDeployment reports whether the service has a deployment that went live, i.e. whether
// there is a container to route to after a start. An external service always has its address.
func (o *Orchestrator) HasLiveDeployment(ctx context.Context, serviceID string) bool {
	if address, err := o.Upstream(ctx, serviceID); err == nil && address != "" {
		return true
	}
	deps, err := o.queries.ListDeploymentsByService(ctx, serviceID)
	if err != nil {
		return false
	}
	for _, d := range deps {
		if d.Status == "live" {
			return true
		}
	}
	return false
}

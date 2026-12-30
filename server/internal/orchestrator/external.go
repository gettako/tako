package orchestrator

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/store/db"
)

// TypeExternal is a service that runs outside Tako. It has domains and an upstream, and no containers.
const TypeExternal = "external"

// ErrExternal means an action needs containers, and the service runs outside Tako.
var ErrExternal = errors.New("Tako does not run this service, it only sends its domains to another address")

// ErrUpstream is why an address cannot be the upstream of a service.
type ErrUpstream string

func (e ErrUpstream) Error() string { return string(e) }

var upstreamName = regexp.MustCompile(`^([a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?\.)+[a-z0-9-]{2,63}$`)

// NormalizeUpstream returns the address as scheme, host and port. The node checks where it leads.
func NormalizeUpstream(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", ErrUpstream("the address must look like https://panel.example.com or http://192.168.1.20:8080")
	}
	if u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", ErrUpstream("the address has only a host and a port, without a path or a password")
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return "", ErrUpstream("the port must be between 1 and 65535")
		}
	}
	host := strings.ToLower(u.Hostname())
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" {
			return "", ErrUpstream("the address must not name a network interface")
		}
		if u.Scheme == "https" {
			return "", ErrUpstream("https needs a name, as the certificate is checked. Use the name, or http")
		}
	} else if !upstreamName.MatchString(host) || strings.HasSuffix(host, ".localhost") {
		return "", ErrUpstream(fmt.Sprintf("%q is not a public name or an IP address", host))
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

// Upstreams maps the external services to their addresses.
func (o *Orchestrator) Upstreams(ctx context.Context) (map[string]string, error) {
	rows, err := o.db.QueryContext(ctx, "SELECT service_id, url FROM service_upstreams")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, address string
		if err := rows.Scan(&id, &address); err != nil {
			return nil, err
		}
		out[id] = address
	}
	return out, rows.Err()
}

// Upstream returns the address of an external service, and "" for any other one.
func (o *Orchestrator) Upstream(ctx context.Context, serviceID string) (address string, err error) {
	err = o.db.QueryRowContext(ctx, "SELECT url FROM service_upstreams WHERE service_id = ?", serviceID).Scan(&address)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return address, err
}

// upstreamCheck is what a node found at an address, see the package upstream of the agent.
type upstreamCheck struct {
	Refused string `json:"refused"`
	Down    string `json:"down"`
}

func (o *Orchestrator) checkUpstream(ctx context.Context, nodeID, address string) (c upstreamCheck, err error) {
	answer, err := o.DispatchContainerActionWithResult(ctx, nodeID, "", "check-upstream:"+address, 15*time.Second)
	if err != nil {
		if strings.HasPrefix(err.Error(), "unsupported action") {
			return c, ErrUpstream(fmt.Sprintf("the agent of node %s is too old for external services, update the node first", o.nodeName(ctx, nodeID)))
		}
		return c, err
	}
	return c, json.Unmarshal([]byte(answer), &c)
}

// PermitUpstream asks a node whether it may send visitors to an address. One that is only down may be
// used.
func (o *Orchestrator) PermitUpstream(ctx context.Context, nodeID, address string) error {
	if o.GetAgentSession(nodeID) == nil {
		return ErrUpstream(fmt.Sprintf("node %s is offline, so it cannot check the address", o.nodeName(ctx, nodeID)))
	}
	c, err := o.checkUpstream(ctx, nodeID, address)
	if err == nil && c.Refused != "" {
		return ErrUpstream("this address cannot be used: " + c.Refused)
	}
	return err
}

// ChangeUpstream sends an external service to a checked address, from the node of its choice. The
// warning is about the old node.
func (o *Orchestrator) ChangeUpstream(ctx context.Context, srv db.Service, address string, target db.Node) (warning string, err error) {
	before, err := o.Upstream(ctx, srv.ID)
	if err != nil {
		return "", err
	}
	if err := o.PermitUpstream(ctx, target.ID, address); err != nil {
		return "", err
	}
	moves := target.ID != srv.NodeID
	o.moveMu.Lock() // no create or move may take the name meanwhile
	defer o.moveMu.Unlock()
	if moves {
		if err := o.refuseDraining(ctx, target.ID); err != nil {
			return "", err
		}
		if taken, err := o.slugTaken(ctx, target.ID, srv.Slug, srv.ID); err != nil {
			return "", err
		} else if taken != "" {
			return "", fmt.Errorf("%w: %s", ErrSlugTaken, taken)
		}
		if missing, err := o.fuguMissing(ctx, srv.ID, target.ID); err != nil {
			return "", err
		} else if missing {
			return "", ErrUpstream(fmt.Sprintf("it must not run without Fugu, and node %s has none", target.Name))
		}
	}
	store := func(ctx context.Context, address, nodeID string) error {
		tx, err := o.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, "UPDATE service_upstreams SET url = ? WHERE service_id = ?", address, srv.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE services SET node_id = ?, status = CASE status WHEN 'unhealthy' THEN 'healthy' ELSE status END, updated_at = CURRENT_TIMESTAMP WHERE id = ?", nodeID, srv.ID); err != nil {
			return err
		}
		return tx.Commit()
	}
	if err := store(ctx, address, target.ID); err != nil {
		return "", err
	}
	if moves {
		// Fugu has to know the service before a route leads through it.
		if err := o.SyncAllFugu(ctx); err != nil {
			return "", err
		}
	}
	o.upstreams.found.Delete(srv.ID) // it was about the old address
	if err := o.SyncServiceRoutes(ctx, srv.ID); err != nil {
		return "", errors.Join(err, store(context.WithoutCancel(ctx), before, srv.NodeID))
	}
	if moves {
		if err := o.sendNoRoutes(ctx, srv.NodeID, srv.Slug); err != nil {
			warning = fmt.Sprintf("Node %s still has the old route: %s", o.nodeName(ctx, srv.NodeID), err)
		}
		o.RequestPlaceholderSync(srv.NodeID)
		o.RequestPlaceholderSync(target.ID)
	}
	o.bus.Publish(events.Event{Type: events.EventServiceUpdated, Payload: map[string]any{"service_id": srv.ID, "node_id": target.ID}})
	go o.checkUpstreams(context.WithoutCancel(ctx))
	return warning, nil
}

func (o *Orchestrator) sendNoRoutes(ctx context.Context, nodeID, slug string) error {
	raw, err := json.Marshal(ServiceRouteSyncPayload{ServiceName: slug})
	if err != nil {
		return err
	}
	return o.DispatchContainerAction(ctx, nodeID, "tako-app-"+slug, "sync-routes:"+string(raw))
}

// upstreamChecks remembers the last check of each external service.
type upstreamChecks struct {
	mu    sync.Mutex // one round at a time
	found sync.Map   // serviceID -> upstreamCheck
}

// StartUpstreamChecks asks the nodes about their external services until ctx ends.
func (o *Orchestrator) StartUpstreamChecks(ctx context.Context, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				o.checkUpstreams(ctx)
			}
		}
	}()
}

func (o *Orchestrator) checkUpstreams(ctx context.Context) {
	o.upstreams.mu.Lock()
	defer o.upstreams.mu.Unlock()
	rows, err := o.db.QueryContext(ctx, "SELECT s.id, s.node_id, u.url FROM services s JOIN service_upstreams u ON u.service_id = s.id")
	if err != nil {
		log.Printf("[orchestrator] external services: %v", err)
		return
	}
	type external struct{ id, node, address string }
	var all []external
	for rows.Next() {
		var e external
		if err := rows.Scan(&e.id, &e.node, &e.address); err == nil {
			all = append(all, e)
		}
	}
	_ = rows.Close()
	var wait sync.WaitGroup
	slots := make(chan struct{}, 10)
	for _, e := range all {
		if o.GetAgentSession(e.node) == nil {
			continue // the service counts as down with its node
		}
		wait.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			c, err := o.checkUpstream(ctx, e.node, e.address)
			if err != nil {
				return // says nothing about the service
			}
			if now, err := o.Upstream(ctx, e.id); err != nil || now != e.address {
				return // changed meanwhile
			}
			last, known := o.upstreams.found.Swap(e.id, c)
			o.recoverExternal(ctx, e.id, e.node)
			if known && (last.(upstreamCheck).Refused != "") == (c.Refused != "") {
				return
			}
			if err := o.SyncServiceRoutes(ctx, e.id); err != nil {
				o.upstreams.found.Delete(e.id) // tried again with the next check
				log.Printf("[orchestrator] routes of the external service %s: %v", e.id, err)
			}
		})
	}
	wait.Wait()
}

// recoverExternal ends the outage of a service whose node was offline, now that the node answered.
func (o *Orchestrator) recoverExternal(ctx context.Context, serviceID, nodeID string) {
	res, err := o.db.ExecContext(ctx, "UPDATE services SET status = 'healthy' WHERE id = ? AND status = 'unhealthy'", serviceID)
	if err != nil {
		log.Printf("[orchestrator] external service %s: %v", serviceID, err)
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		o.bus.Publish(events.Event{Type: events.EventServiceUpdated, Payload: map[string]any{"service_id": serviceID, "node_id": nodeID, "status": "healthy"}})
	}
}

// upstreamRefused reports whether the last check found an address that no route may lead to. The
// owner of a name can point it at the node itself after Tako accepted it.
func (o *Orchestrator) upstreamRefused(serviceID string) bool {
	found, ok := o.upstreams.found.Load(serviceID)
	return ok && found.(upstreamCheck).Refused != ""
}

// ExternalHealth is the state of an external service, empty before its first check.
func (o *Orchestrator) ExternalHealth(serviceID string) HealthChange {
	found, ok := o.upstreams.found.Load(serviceID)
	if !ok {
		return HealthChange{}
	}
	switch c := found.(upstreamCheck); {
	case c.Refused != "":
		return HealthChange{State: HealthDown, Detail: "Its address cannot be used: " + c.Refused}
	case c.Down != "":
		return HealthChange{State: HealthDown, Detail: c.Down}
	}
	return HealthChange{State: HealthRunning}
}

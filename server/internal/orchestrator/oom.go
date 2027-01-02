package orchestrator

import (
	"context"
	"fmt"
	"log"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// OOMWindow is how far back OOM kills count toward a service's summary.
const OOMWindow = 24 * time.Hour

// OOMSummary is a service's OOM kills inside OOMWindow.
type OOMSummary struct {
	Kills int
	Last  time.Time
}

// recordContainerEvents stores the OOM kills an agent reported and leaves an audit entry for
// each new one. Events for containers that belong to no service on the node are ignored.
func (o *Orchestrator) recordContainerEvents(ctx context.Context, nodeID string, evs []*takov1.ContainerEvent) {
	for _, ev := range evs {
		if ev.GetKind() != "oom" {
			continue
		}
		serviceID, slug := o.serviceOfContainer(ctx, nodeID, ev.GetContainerName())
		if serviceID == "" {
			continue
		}
		at := time.Unix(ev.GetTimestamp(), 0).UTC()
		if ev.GetTimestamp() == 0 {
			at = time.Now().UTC()
		}
		res, err := o.db.ExecContext(ctx, "INSERT OR IGNORE INTO service_oom_events (id, service_id, node_id, container_name, occurred_at) VALUES (?, ?, ?, ?, ?)",
			"oom-"+randomHex(8), serviceID, nodeID, ev.GetContainerName(), at)
		if err != nil {
			log.Printf("[orchestrator] could not record OOM kill of %s: %v", ev.GetContainerName(), err)
			continue
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue // a heartbeat that was retried
		}
		_, _ = o.RecordAudit(ctx, AuditLogInput{
			ActorID:    "system",
			ActorName:  "Tako",
			Action:     "service_oom_killed",
			TargetType: "service",
			TargetID:   serviceID,
			TargetName: slug,
			Metadata: map[string]any{
				"node":      nodeID,
				"container": ev.GetContainerName(),
				"message":   fmt.Sprintf("%s was killed for exceeding its memory limit", slug),
			},
		})
	}
}

// serviceOfContainer returns the service on nodeID that a container belongs to, or nothing. A Compose
// file may give a container a name of its own, which only the samples of the agent can place.
func (o *Orchestrator) serviceOfContainer(ctx context.Context, nodeID, container string) (id, slug string) {
	for id := range o.servicesOwningContainers(ctx, nodeID, []string{container}) {
		if srv, err := o.queries.GetServiceByID(ctx, id); err == nil {
			return srv.ID, srv.Slug
		}
	}
	services, err := o.queries.ListServicesByNode(ctx, nodeID)
	if err != nil {
		log.Printf("[orchestrator] could not find the service of %s: %v", container, err)
		return "", ""
	}
	for _, srv := range services {
		for _, c := range o.GetServiceContainerRuntimes(srv.ID, srv.Slug) {
			if c.Name == container {
				return srv.ID, srv.Slug
			}
		}
	}
	return "", ""
}

// OOMSummaries returns the OOM kills of each service inside OOMWindow, keyed by service id.
// Times are read from the typed column and aggregated here: an aggregate such as MAX() hands
// the driver back as text, which is how lastOomAt once came out as the zero time.
func (o *Orchestrator) OOMSummaries(ctx context.Context) map[string]OOMSummary {
	out := map[string]OOMSummary{}
	rows, err := o.db.QueryContext(ctx, "SELECT service_id, occurred_at FROM service_oom_events WHERE occurred_at >= ?", time.Now().UTC().Add(-OOMWindow))
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var at time.Time
		if rows.Scan(&id, &at) != nil {
			continue
		}
		s := out[id]
		s.Kills++
		if at.After(s.Last) {
			s.Last = at.UTC()
		}
		out[id] = s
	}
	return out
}

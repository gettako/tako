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
		var serviceID, slug string
		for _, cand := range extractSlugCandidatesFromContainerName(ev.GetContainerName()) {
			err := o.db.QueryRowContext(ctx, "SELECT id, slug FROM services WHERE slug = ? AND node_id = ?", cand, nodeID).Scan(&serviceID, &slug)
			if err == nil {
				break
			}
			serviceID = ""
		}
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

// OOMSummaries returns the OOM kills of each service inside OOMWindow, keyed by service id.
func (o *Orchestrator) OOMSummaries(ctx context.Context) map[string]OOMSummary {
	out := map[string]OOMSummary{}
	rows, err := o.db.QueryContext(ctx, "SELECT service_id, COUNT(*), MAX(occurred_at) FROM service_oom_events WHERE occurred_at >= ? GROUP BY service_id", time.Now().UTC().Add(-OOMWindow))
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var s OOMSummary
		var last any
		if rows.Scan(&id, &s.Kills, &last) == nil {
			switch v := last.(type) {
			case time.Time:
				s.Last = v.UTC()
			case string:
				s.Last, _ = time.Parse(time.RFC3339Nano, v)
			}
			out[id] = s
		}
	}
	return out
}

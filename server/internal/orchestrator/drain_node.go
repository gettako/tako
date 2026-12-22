package orchestrator

import (
	"context"
	"errors"
	"fmt"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/store/db"
)

// ErrNodeDraining wraps the refusal to deploy to a node that is being emptied.
var ErrNodeDraining = errors.New("the node is being drained")

// movesAtOnce limits how many moves run together: emptying a node can start dozens, and each may
// build an image on the target.
const movesAtOnce = 2

// refuseDraining returns an error when nothing new may be deployed to the node.
func (o *Orchestrator) refuseDraining(ctx context.Context, nodeID string) error {
	node, err := o.queries.GetNodeByID(ctx, nodeID)
	if err != nil || node.Draining == 0 {
		return nil // an unknown node is reported by whatever needs it
	}
	return fmt.Errorf("%w: nothing new is deployed to %s. Move the service to another node, or stop draining %s", ErrNodeDraining, node.Name, node.Name)
}

// SetNodeDraining marks a node as being emptied, or returns it to normal. Services on it keep
// running either way.
func (o *Orchestrator) SetNodeDraining(ctx context.Context, node db.Node, draining bool) error {
	value, action := 0, "undrain_node"
	if draining {
		value, action = 1, "drain_node"
	}
	if _, err := o.db.ExecContext(ctx, "UPDATE nodes SET draining = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", value, node.ID); err != nil {
		return err
	}
	if (node.Draining != 0) != draining {
		_, _ = o.RecordAudit(ctx, AuditLogInput{Action: action, TargetType: "node", TargetID: node.ID, TargetName: node.Name})
	}
	o.bus.Publish(events.Event{Type: events.EventNodeStatusChanged, Payload: map[string]any{
		"node_id": node.ID, "name": node.Name, "status": node.Status,
	}})
	return nil
}

// NodeDrained reports whether a node has nothing left on it: no services, none on their way to it,
// and no containers of moved services still being removed.
func (o *Orchestrator) NodeDrained(ctx context.Context, node db.Node) bool {
	if node.Draining == 0 {
		return false
	}
	o.leavingMu.Lock()
	leaving := len(o.leaving[node.ID])
	o.leavingMu.Unlock()
	var busy int
	err := o.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM services WHERE node_id = ?1)
		+ (SELECT COUNT(*) FROM deployments WHERE move_to = ?1 AND status IN ('queued', 'building', 'deploying'))`,
		node.ID).Scan(&busy)
	return err == nil && busy == 0 && leaving == 0
}

// noteLeaving counts the services whose containers are still being removed from a node.
func (o *Orchestrator) noteLeaving(nodeID, slug string, change int) {
	o.leavingMu.Lock()
	defer o.leavingMu.Unlock()
	if o.leaving == nil {
		o.leaving = map[string]map[string]int{}
	}
	if o.leaving[nodeID] == nil {
		o.leaving[nodeID] = map[string]int{}
	}
	if o.leaving[nodeID][slug] += change; o.leaving[nodeID][slug] <= 0 {
		delete(o.leaving[nodeID], slug)
	}
}

package orchestrator

import (
	"context"
	"encoding/json"
	"log"

	"gettako.dev/tako/internal/store/db"
)

// sendRoutes gives a service's routes to its node, and remembers when that failed.
func (o *Orchestrator) sendRoutes(ctx context.Context, srv db.Service, payload ServiceRouteSyncPayload) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	// Marked before sending: a request that is cut off must not leave the routes unnoticed.
	mark := context.WithoutCancel(ctx)
	if _, err := o.db.ExecContext(mark, "UPDATE services SET routes_pending = routes_pending + 1 WHERE id = ?", srv.ID); err != nil {
		return err
	}
	var version int64
	if err := o.db.QueryRowContext(mark, "SELECT routes_pending FROM services WHERE id = ?", srv.ID).Scan(&version); err != nil {
		return err
	}
	if err := o.DispatchContainerAction(ctx, srv.NodeID, "tako-app-"+srv.Slug, "sync-routes:"+string(raw)); err != nil {
		return err
	}
	// A newer change that is still under way keeps its mark.
	_, err = o.db.ExecContext(mark, "UPDATE services SET routes_pending = 0 WHERE id = ? AND routes_pending = ?", srv.ID, version)
	return err
}

// ResendPendingRoutes sends the routes a node missed. It is called when the node's agent connects.
func (o *Orchestrator) ResendPendingRoutes(ctx context.Context, nodeID string) {
	rows, err := o.db.QueryContext(ctx, "SELECT id, status FROM services WHERE node_id = ? AND routes_pending > 0", nodeID)
	if err != nil {
		log.Printf("[orchestrator] could not look for routes that %s missed: %v", nodeID, err)
		return
	}
	stopped := map[string]bool{}
	for rows.Next() {
		var id, status string
		if err := rows.Scan(&id, &status); err == nil {
			stopped[id] = status == "stopped"
		}
	}
	_ = rows.Close()
	for id, isStopped := range stopped {
		send := o.SyncServiceRoutes
		if isStopped {
			send = o.RemoveServiceRoutes
		}
		if err := send(ctx, id); err != nil {
			log.Printf("[orchestrator] could not send the routes of %s to %s: %v", id, nodeID, err)
		}
	}
}

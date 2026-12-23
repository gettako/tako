package orchestrator

import (
	"context"
	"errors"
	"fmt"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/store/db"
)

// StatusNotDeployed is a service that was created and never deployed: it has no container and no
// route. Its first deployment ends this state for good, also when it fails.
const StatusNotDeployed = "not_deployed"

// ErrNotDeployed means an action needs containers that a service does not have yet.
var ErrNotDeployed = errors.New("the service has not been deployed yet. Deploy it first")

// ErrAlreadyDeployed means the target node of a service can no longer simply be changed.
var ErrAlreadyDeployed = errors.New("the service has been deployed, so its node changes with a move")

// AwaitsFirstDeploy reports whether nobody has deployed the service yet. A push that arrives while
// the first deployment is still running is not lost: it counts as deployed from then on.
func (o *Orchestrator) AwaitsFirstDeploy(ctx context.Context, srv db.Service) (bool, error) {
	if srv.Status != StatusNotDeployed {
		return false, nil
	}
	var active int
	err := o.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deployments
		WHERE service_id = ? AND status IN ('queued', 'building', 'deploying')`, srv.ID).Scan(&active)
	return active == 0, err
}

// ChangeTargetNode sets the node a service will be deployed to. It only works before the first
// deployment; after that the service has containers to move.
func (o *Orchestrator) ChangeTargetNode(ctx context.Context, srv db.Service, target db.Node) error {
	o.moveMu.Lock() // no create or move may take the name meanwhile
	defer o.moveMu.Unlock()
	if srv.Status != StatusNotDeployed {
		return ErrAlreadyDeployed
	}
	if err := o.refuseDraining(ctx, target.ID); err != nil {
		return err
	}
	if taken, err := o.slugTaken(ctx, target.ID, srv.Slug, srv.ID); err != nil {
		return err
	} else if taken != "" {
		return fmt.Errorf("%w: %s", ErrSlugTaken, taken)
	}
	var attempts int
	if err := o.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM deployments WHERE service_id = ? AND status = 'cancelled'", srv.ID).Scan(&attempts); err != nil {
		return err
	}
	if attempts > 0 {
		// A cancelled first deployment may have got as far as a container.
		if err := o.removeFromNode(ctx, srv.NodeID, srv.Slug); err != nil {
			return fmt.Errorf("the containers of the cancelled deployment are still on %s: %w", o.nodeName(ctx, srv.NodeID), err)
		}
	}
	// A deployment that starts meanwhile already has the old node.
	res, err := o.db.ExecContext(ctx, `UPDATE services SET node_id = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND status = ? AND NOT EXISTS (
			SELECT 1 FROM deployments WHERE service_id = services.id AND status IN ('queued', 'building', 'deploying'))`,
		target.ID, srv.ID, StatusNotDeployed)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrAlreadyDeployed
	}
	o.bus.Publish(events.Event{Type: events.EventServiceUpdated, Payload: map[string]any{"service_id": srv.ID, "node_id": target.ID}})
	o.RequestPlaceholderSync(srv.NodeID)
	o.RequestPlaceholderSync(target.ID)
	return nil
}

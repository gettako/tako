package orchestrator

import (
	"context"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/store/db"
)

// serviceChanged tells open consoles to read the services and the deployment queue again. They do
// not poll for them.
func (o *Orchestrator) serviceChanged(serviceID string) {
	o.bus.Publish(events.Event{Type: events.EventServiceUpdated, Payload: map[string]any{"service_id": serviceID}})
}

// endDeployment records how a deployment ended.
func (o *Orchestrator) endDeployment(ctx context.Context, serviceID string, result db.UpdateDeploymentStatusParams) error {
	if err := o.queries.UpdateDeploymentStatus(ctx, result); err != nil {
		return err
	}
	o.serviceChanged(serviceID)
	if srv, err := o.queries.GetServiceByID(ctx, serviceID); err == nil {
		o.RequestPlaceholderSync(srv.NodeID) // the page no longer says "being deployed"
	}
	return nil
}

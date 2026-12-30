package orchestrator

import (
	"context"

	"gettako.dev/tako/internal/events"
)

func (o *Orchestrator) BeginTraefikRestart(nodeID string) func(context.Context, bool) {
	changed := func() {
		o.bus.Publish(events.Event{
			Type:    events.EventNodeIngressChanged,
			Payload: map[string]string{"node_id": nodeID},
		})
	}
	o.traefikRestarts.Store(nodeID, struct{}{})
	changed()
	return func(ctx context.Context, running bool) {
		if running && o.GetAgentSession(nodeID) != nil {
			o.setIngressStatus(ctx, nodeID, "active")
		}
		o.traefikRestarts.Delete(nodeID)
		changed()
	}
}

func (o *Orchestrator) TraefikRestarting(nodeID string) bool {
	_, restarting := o.traefikRestarts.Load(nodeID)
	return restarting
}

package orchestrator

import "context"

// OnAgentConnect sets what runs, in a goroutine of its own, each time the agent of a node connects.
func (o *Orchestrator) OnAgentConnect(fn func(ctx context.Context, nodeID string)) {
	o.onAgentConnect.Store(&fn)
}

// AgentConnected runs what OnAgentConnect set for the node whose agent just connected.
func (o *Orchestrator) AgentConnected(ctx context.Context, nodeID string) {
	if fn := o.onAgentConnect.Load(); fn != nil {
		go (*fn)(ctx, nodeID)
	}
}

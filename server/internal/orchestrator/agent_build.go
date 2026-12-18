package orchestrator

import (
	"context"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// setAgentBuild stores the build identity an agent reports. Agents that predate the report send
// nothing, and then the previously stored value is kept.
func (o *Orchestrator) setAgentBuild(ctx context.Context, nodeID string, req *takov1.HeartbeatRequest) {
	if req.GetAgentCommit() == "" {
		return
	}
	_, _ = o.db.ExecContext(ctx, `UPDATE nodes SET agent_commit = ?, agent_channel = ?, agent_build_time = ? WHERE id = ?`,
		req.GetAgentCommit(), req.GetAgentChannel(), req.GetAgentBuildTime(), nodeID)
}

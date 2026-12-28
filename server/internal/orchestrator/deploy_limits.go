package orchestrator

import (
	"context"
	"fmt"
	"strconv"
)

// resourcesStep is the step in which the agent refuses a deploy for the resources of its node.
const resourcesStep = "Queued"

// DeployLimits is the least a node has to have free for a deployment to start. 0 is no limit.
type DeployLimits struct {
	MinFreeDiskMB   int64 `json:"minFreeDiskMb"`
	MinFreeMemoryMB int64 `json:"minFreeMemoryMb"`
}

const maxDeployLimitMB = 1 << 20 // 1 TB

func (l DeployLimits) Check() error {
	for _, mb := range []int64{l.MinFreeDiskMB, l.MinFreeMemoryMB} {
		if mb < 0 || mb > maxDeployLimitMB {
			return fmt.Errorf("a limit must be from 0 to %d MB", maxDeployLimitMB)
		}
	}
	return nil
}

func (o *Orchestrator) DeployLimits(ctx context.Context, nodeID string) (l DeployLimits, err error) {
	err = o.db.QueryRowContext(ctx, "SELECT min_free_disk_mb, min_free_memory_mb FROM nodes WHERE id = ?", nodeID).Scan(&l.MinFreeDiskMB, &l.MinFreeMemoryMB)
	return l, err
}

func (o *Orchestrator) SetDeployLimits(ctx context.Context, nodeID string, l DeployLimits) error {
	_, err := o.db.ExecContext(ctx, "UPDATE nodes SET min_free_disk_mb = ?, min_free_memory_mb = ? WHERE id = ?", l.MinFreeDiskMB, l.MinFreeMemoryMB, nodeID)
	return err
}

// limitDeploy has the agent check its node before a deploy. A rollback and a change of the number of
// replicas are how one gets out of trouble, so they always start.
func (o *Orchestrator) limitDeploy(ctx context.Context, nodeID, trigger string, env map[string]string) error {
	switch trigger {
	case "auto_rollback", "manual_rollback", "scale", "autoscale":
		return nil
	}
	l, err := o.DeployLimits(ctx, nodeID)
	if err != nil {
		return err
	}
	env["_TAKO_MIN_FREE_DISK_MB"] = strconv.FormatInt(l.MinFreeDiskMB, 10)
	env["_TAKO_MIN_FREE_MEMORY_MB"] = strconv.FormatInt(l.MinFreeMemoryMB, 10)
	return nil
}

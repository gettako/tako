package orchestrator

import (
	"context"
	"strings"
)

// ActiveDeployment is a deployment that has not finished yet.
type ActiveDeployment struct {
	ID          string `json:"id"`
	ServiceName string `json:"serviceName"`
	NodeID      string `json:"nodeId"`
	Status      string `json:"status"`
}

// staleDeploymentWindow bounds how old an unfinished deployment can be and still count as active.
// The pipeline gives up after 15 minutes, so older rows are leftovers and must not block updates.
const staleDeploymentWindow = "-20 minutes"

// ActiveDeployments lists queued, building and deploying deployments on the given nodes, or on every
// node when nodeIDs is empty.
func (o *Orchestrator) ActiveDeployments(ctx context.Context, nodeIDs []string) ([]ActiveDeployment, error) {
	query := `SELECT d.id, s.name, s.node_id, d.status FROM deployments d JOIN services s ON s.id = d.service_id
		WHERE d.status IN ('queued', 'building', 'deploying') AND d.created_at > datetime('now', ?)`
	args := []any{staleDeploymentWindow}
	if len(nodeIDs) > 0 {
		in := " IN (?" + strings.Repeat(",?", len(nodeIDs)-1) + ")"
		query += " AND (s.node_id" + in + " OR d.move_to" + in + ")" // a move involves both nodes
		for range 2 {
			for _, id := range nodeIDs {
				args = append(args, id)
			}
		}
	}
	query += " ORDER BY d.created_at"
	rows, err := o.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ActiveDeployment
	for rows.Next() {
		var a ActiveDeployment
		if err := rows.Scan(&a.ID, &a.ServiceName, &a.NodeID, &a.Status); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

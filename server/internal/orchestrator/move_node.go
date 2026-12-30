package orchestrator

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/store/db"
)

// MoveBlockers says why a service cannot move to a node, or returns nothing when it can. Only
// what can be recreated from the database moves, so anything that keeps state on its node stays.
func (o *Orchestrator) MoveBlockers(ctx context.Context, srv db.Service, target db.Node) ([]string, error) {
	if srv.Status == StatusNotDeployed {
		return []string{"it has not been deployed yet, so there is nothing to move. Choose another target node in its general settings"}, nil
	}
	var out []string
	switch {
	case srv.Type == TypeExternal:
		return []string{"it runs outside Tako. Choose another node beside its address"}, nil
	case srv.Type == "database":
		out = append(out, "it is a database, and its data would stay behind")
	case NormalizeServiceType(srv.Type, srv.Image, srv.Repository, srv.ComposeFile) == "compose":
		out = append(out, "it is a Compose stack, which can keep data in volumes that would stay behind")
	}
	var volumes []ServiceVolume
	if raw := strings.TrimSpace(srv.Volumes); raw != "" {
		if err := json.Unmarshal([]byte(raw), &volumes); err != nil {
			return nil, fmt.Errorf("read the volumes: %w", err)
		}
	}
	for _, v := range volumes {
		kind := "volume"
		if v.Type == "bind" {
			kind = "bind mount"
		}
		out = append(out, fmt.Sprintf("the data in its %s %s (%s) would stay behind", kind, v.Source, v.Target))
	}
	if srv.Status == "stopped" {
		out = append(out, "it is stopped, and a move has to start it to know that it works. Start it first")
	}

	if source, err := o.queries.GetNodeByID(ctx, srv.NodeID); err != nil || o.GetAgentSession(srv.NodeID) == nil {
		name := srv.NodeID
		if err == nil {
			name = source.Name
		}
		out = append(out, fmt.Sprintf("its node %s is offline, so the old containers could not be removed", name))
	}
	if target.Draining != 0 {
		out = append(out, fmt.Sprintf("node %s is being drained", target.Name))
	}
	if o.GetAgentSession(target.ID) == nil {
		out = append(out, fmt.Sprintf("node %s is offline", target.Name))
	}
	domains, err := o.queries.ListServiceDomains(ctx, srv.ID)
	if err != nil {
		return nil, err
	}
	if len(domains) > 0 {
		switch target.IngressStatus {
		case "disabled":
			out = append(out, fmt.Sprintf("it has domains, and node %s has no ingress to serve them", target.Name))
		case "degraded":
			out = append(out, fmt.Sprintf("it has domains, and Traefik on node %s is not running", target.Name))
		}
	}

	if unprotected, err := o.fuguMissing(ctx, srv.ID, target.ID); err != nil {
		return nil, err
	} else if unprotected {
		out = append(out, fmt.Sprintf("it must not run without Fugu, and node %s has none", target.Name))
	}

	// Containers are named after the slug, which is only unique within a project.
	if taken, err := o.slugTaken(ctx, target.ID, srv.Slug, srv.ID); err != nil {
		return nil, err
	} else if taken != "" {
		out = append(out, taken)
	}
	var active int
	if err := o.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deployments
		WHERE service_id = ? AND status IN ('queued', 'building', 'deploying') AND created_at > datetime('now', ?)`,
		srv.ID, staleDeploymentWindow).Scan(&active); err != nil {
		return nil, err
	}
	if active > 0 {
		out = append(out, "a deployment of it is still running")
	}
	return out, nil
}

// ErrSlugTaken means a node already has containers and routes under the service's name.
var ErrSlugTaken = errors.New("the name is taken")

// slugTaken says why a service cannot use slug on a node, or returns "" when it can. Containers,
// routes and images are named after the slug alone, so two services would replace each other.
func (o *Orchestrator) slugTaken(ctx context.Context, nodeID, slug, exceptID string) (string, error) {
	node := o.nodeName(ctx, nodeID)
	o.leavingMu.Lock()
	leaving := o.leaving[nodeID][slug] > 0
	o.leavingMu.Unlock()
	if leaving {
		return fmt.Sprintf("the old containers of %s are still being removed from node %s", slug, node), nil
	}
	var project string
	err := o.db.QueryRowContext(ctx, `SELECT COALESCE(p.name, s.project_id) FROM services s LEFT JOIN projects p ON p.id = s.project_id
		WHERE lower(s.slug) = lower(?1) AND s.id != ?2 AND (s.node_id = ?3 OR s.id IN (
			SELECT service_id FROM deployments WHERE move_to = ?3 AND status IN ('queued', 'building', 'deploying')))
		LIMIT 1`, slug, exceptID, nodeID).Scan(&project)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("node %s already runs a service named %s, in project %s", node, slug, project), nil
}

// cancelSettleTime lets a cancelled deploy finish the Docker call it is in, which may create a
// container.
var cancelSettleTime = 3 * time.Second

// ErrMoveBlocked wraps the reasons a move was refused.
var ErrMoveBlocked = errors.New("the service cannot move")

// MoveServiceToNode deploys the service on another node. The service keeps running where it is
// until that deployment is live; only then does it change node and lose its old containers.
func (o *Orchestrator) MoveServiceToNode(ctx context.Context, srv db.Service, target db.Node) (*db.Deployment, error) {
	o.moveMu.Lock() // two moves of one service must not both find it free
	defer o.moveMu.Unlock()
	blockers, err := o.MoveBlockers(ctx, srv, target)
	if err != nil {
		return nil, err
	}
	if len(blockers) > 0 {
		return nil, fmt.Errorf("%w: %s", ErrMoveBlocked, strings.Join(blockers, "; "))
	}
	from := o.nodeName(ctx, srv.NodeID)
	return o.createDeployment(ctx, srv, deployOptions{
		commit:  o.liveCommit(ctx, srv),
		trigger: "move",
		message: fmt.Sprintf("Move from %s to %s", from, target.Name),
		moveTo:  target.ID,
	})
}

// liveCommit returns the revision that serves now. The service's own commit may be one that failed
// to deploy, or one that is still being built.
func (o *Orchestrator) liveCommit(ctx context.Context, srv db.Service) string {
	commit := srv.CommitHash
	_ = o.db.QueryRowContext(ctx, "SELECT commit_hash FROM deployments WHERE service_id = ? AND status = 'live' ORDER BY created_at DESC, rowid DESC LIMIT 1", srv.ID).Scan(&commit)
	return commit
}

func (o *Orchestrator) nodeName(ctx context.Context, nodeID string) string {
	if n, err := o.queries.GetNodeByID(ctx, nodeID); err == nil {
		return n.Name
	}
	return nodeID
}

// moveTarget returns the node a deployment moves its service to, or "" for any other deployment.
func (o *Orchestrator) moveTarget(ctx context.Context, depID string) string {
	var target string
	_ = o.db.QueryRowContext(ctx, "SELECT move_to FROM deployments WHERE id = ?", depID).Scan(&target)
	return target
}

// completeMove hands the service over to the node its live deployment runs on, and removes what is
// left on the old one in the background. It reports false when the service is gone.
func (o *Orchestrator) completeMove(ctx context.Context, srv db.Service, depID, target string) bool {
	current, err := o.queries.GetServiceByID(ctx, srv.ID)
	if err != nil {
		return false
	}
	if current.NodeID == target {
		return true
	}
	o.noteLeaving(current.NodeID, current.Slug, 1)
	if _, err := o.db.ExecContext(ctx, "UPDATE services SET node_id = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", target, srv.ID); err != nil {
		o.noteLeaving(current.NodeID, current.Slug, -1)
		log.Printf("[orchestrator] move of %s to %s: %v", srv.Slug, target, err)
		return false
	}
	o.bus.Publish(events.Event{Type: events.EventServiceUpdated, Payload: map[string]any{"service_id": srv.ID, "node_id": target}})
	go o.leaveNode(context.WithoutCancel(ctx), current, depID, target)
	return true
}

// leaveRetryInterval is how long a node gets before the removal of a moved service is tried again.
var leaveRetryInterval = time.Minute

// leaveNode removes a service that has moved to target from the node it was on, and records it. The
// node does not count as drained before that worked.
func (o *Orchestrator) leaveNode(ctx context.Context, current db.Service, depID, target string) {
	from, to := o.nodeName(ctx, current.NodeID), o.nodeName(ctx, target)
	note := fmt.Sprintf("Service moved to %s. Removed its containers and routes from %s.", to, from)
	leftover := ""
	if err := o.removeFromNode(ctx, current.NodeID, current.Slug); err != nil {
		leftover = err.Error()
		note = fmt.Sprintf("Service moved to %s, but its old containers on %s could not be removed: %s. This is tried again every minute.", to, from, leftover)
	} else {
		o.noteLeaving(current.NodeID, current.Slug, -1)
	}
	_, _ = o.db.ExecContext(ctx, "UPDATE deployments SET logs = logs || ? WHERE id = ?",
		fmt.Sprintf("[%s] [Move] %s\n", time.Now().UTC().Format("15:04:05"), note), depID)
	_, _ = o.RecordAudit(ctx, AuditLogInput{
		Action: "move_service_node", TargetType: "service", TargetID: current.ID, TargetName: current.Name,
		Metadata: map[string]any{"fromNodeId": current.NodeID, "toNodeId": target, "deploymentId": depID, "notRemoved": leftover},
	})
	o.RequestPlaceholderSync(current.NodeID)
	o.RequestPlaceholderSync(target)

	for leftover != "" {
		time.Sleep(leaveRetryInterval)
		if _, err := o.queries.GetNodeByID(ctx, current.NodeID); errors.Is(err, sql.ErrNoRows) {
			o.noteLeaving(current.NodeID, current.Slug, -1) // the node was removed from the cluster
			return
		}
		if err := o.removeFromNode(ctx, current.NodeID, current.Slug); err != nil {
			continue
		}
		leftover = ""
		o.noteLeaving(current.NodeID, current.Slug, -1)
		_, _ = o.db.ExecContext(ctx, "UPDATE deployments SET logs = logs || ? WHERE id = ?",
			fmt.Sprintf("[%s] [Move] Removed the old containers and routes from %s.\n", time.Now().UTC().Format("15:04:05"), from), depID)
	}
}

// abandonMove cleans up the target node after a move that did not go live. The service never left
// its old node.
func (o *Orchestrator) abandonMove(ctx context.Context, srv db.Service, depID, target string) {
	if current, err := o.queries.GetServiceByID(ctx, srv.ID); err == nil && current.NodeID == target {
		return
	}
	// It may still run, when it was cancelled or timed out.
	_ = o.DispatchContainerAction(ctx, target, depID, "cancel-deploy")
	time.Sleep(cancelSettleTime)
	if err := o.removeFromNode(ctx, target, srv.Slug); err != nil {
		log.Printf("[orchestrator] clean up after the failed move %s of %s: %v", depID, srv.Slug, err)
	}
	o.RequestPlaceholderSync(target)
}

func (o *Orchestrator) removeFromNode(ctx context.Context, nodeID, slug string) error {
	// Containers get ten seconds each to stop.
	_, err := o.DispatchContainerActionWithResult(ctx, nodeID, "tako-app-"+slug, "remove", 2*time.Minute)
	return err
}

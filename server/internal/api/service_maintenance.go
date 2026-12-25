package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

// maintenanceErrorStatus tells a service that has nothing to close from a node that did not do it.
func maintenanceErrorStatus(err error) int {
	if errors.Is(err, orchestrator.ErrNotDeployed) {
		return http.StatusConflict
	}
	return http.StatusBadGateway
}

// shownStatus is the state of a service as visitors meet it. A deploy, a start and a returning node
// make the container healthy, but the maintenance page stays until someone ends maintenance.
func shownStatus(s db.Service) string {
	if s.MaintenanceMode != 0 && (s.Status == "healthy" || s.Status == "running") {
		return "maintenance"
	}
	return s.Status
}

// setMaintenance closes or reopens a service on its node. When the node does not apply it, the
// service keeps its old state: it must not look closed while visitors still reach it.
func setMaintenance(ctx context.Context, orch *orchestrator.Orchestrator, srv db.Service, enabled bool) (*db.Service, error) {
	if srv.Status == orchestrator.StatusNotDeployed {
		return nil, orchestrator.ErrNotDeployed // maintenance would give it a route
	}
	updated, err := orch.UpdateService(ctx, srv.ID, orchestrator.UpdateServiceParams{MaintenanceMode: &enabled})
	if err != nil {
		return nil, err
	}
	if srv.Status == "stopped" {
		return updated, nil // it keeps no route, and Start brings back the one that fits
	}
	hasLive := orch.HasLiveDeployment(ctx, srv.ID)
	if !hasLive {
		_, hasLive = orch.GetLatestServiceTelemetry(srv.ID, srv.Slug)
	}
	status := updated.Status
	switch {
	case enabled:
		status = "maintenance"
	case hasLive:
		status = "healthy"
	case status == "maintenance" || status == "unhealthy":
		status = "stopped"
	}
	setStatus := func(ctx context.Context, status string) {
		_ = orch.Queries().UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: srv.ID, Status: status})
	}
	if status != updated.Status {
		setStatus(ctx, status)
		updated.Status = status
	}
	// Without anything live there is nothing to close, and the routes follow when the node is back.
	if err := orch.SyncServiceRoutes(ctx, srv.ID); err != nil && hasLive {
		ctx = context.WithoutCancel(ctx)
		was := srv.MaintenanceMode != 0
		_, _ = orch.UpdateService(ctx, srv.ID, orchestrator.UpdateServiceParams{MaintenanceMode: &was})
		setStatus(ctx, srv.Status)
		return nil, fmt.Errorf("maintenance mode was not changed, because the node did not apply it: %w", err)
	}
	return updated, nil
}

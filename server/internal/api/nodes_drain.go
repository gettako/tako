package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

// DrainService is a service on a node that is being emptied.
type DrainService struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ProjectID string `json:"projectId"`
	// Blockers are the reasons it stays, empty when it moves.
	Blockers []string `json:"blockers"`
	// DeploymentID is the deployment that moves it, once started.
	DeploymentID string `json:"deploymentId,omitempty"`
}

type DrainPreview struct {
	Services []DrainService `json:"services"`
	// Domains compares where the domains of the services that move point now with the target node.
	Domains []MoveNodeDomain `json:"domains"`
}

// deployErrorStatus is the status for an error of starting a deployment.
func deployErrorStatus(err error) int {
	if errors.Is(err, orchestrator.ErrNodeDraining) || errors.Is(err, orchestrator.ErrNotDeployed) ||
		errors.Is(err, orchestrator.ErrAlreadyDeployed) || errors.Is(err, orchestrator.ErrExternal) || errors.Is(err, orchestrator.ErrSlugTaken) {
		return http.StatusConflict
	}
	if errors.Is(err, orchestrator.ErrUnknownDatabaseType) {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

func nodeFromPath(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator) (db.Node, bool) {
	node, err := orch.Queries().GetNodeByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		RespondError(w, http.StatusNotFound, "node not found")
	}
	return node, err == nil
}

// drainTarget loads the node the services move to, or writes the error and returns false.
func drainTarget(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, node db.Node, id string) (db.Node, bool) {
	target, err := orch.Queries().GetNodeByID(r.Context(), strings.TrimSpace(id))
	if err != nil {
		RespondError(w, http.StatusNotFound, "target node not found")
		return target, false
	}
	if target.ID == node.ID {
		RespondError(w, http.StatusBadRequest, "the services already run on this node")
		return target, false
	}
	return target, true
}

func handleDrainPreview(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		node, ok := nodeFromPath(w, r, orch)
		if !ok {
			return
		}
		target, ok := drainTarget(w, r, orch, node, r.URL.Query().Get("targetNodeId"))
		if !ok {
			return
		}
		services, err := orch.Queries().ListServicesByNode(r.Context(), node.ID)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out := DrainPreview{Services: []DrainService{}}
		var domains []db.ServiceDomain
		for _, srv := range services {
			blockers, err := orch.MoveBlockers(r.Context(), srv, target)
			if err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}
			out.Services = append(out.Services, DrainService{ID: srv.ID, Name: srv.Name, ProjectID: srv.ProjectID, Blockers: nonNil(blockers)})
			if len(blockers) == 0 {
				own, err := orch.Queries().ListServiceDomains(r.Context(), srv.ID)
				if err != nil {
					RespondError(w, http.StatusInternalServerError, err.Error())
					return
				}
				domains = append(domains, own...)
			}
		}
		out.Domains = domainsAgainstNode(r.Context(), orch, domains, target.ID)
		RespondJSON(w, http.StatusOK, out)
	}
}

// handleDrainNode marks the node and, with a target, moves everything that can move there.
func handleDrainNode(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			TargetNodeID string `json:"targetNodeId"`
		}
		if err := DecodeJSON(r, &req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		node, ok := nodeFromPath(w, r, orch)
		if !ok {
			return
		}
		var target db.Node
		if req.TargetNodeID != "" {
			if target, ok = drainTarget(w, r, orch, node, req.TargetNodeID); !ok {
				return
			}
		}
		if err := orch.SetNodeDraining(r.Context(), node, true); err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out := []DrainService{}
		if req.TargetNodeID != "" {
			services, err := orch.Queries().ListServicesByNode(r.Context(), node.ID)
			if err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}
			for _, srv := range services {
				item := DrainService{ID: srv.ID, Name: srv.Name, ProjectID: srv.ProjectID, Blockers: []string{}}
				// One service that stays does not hold up the others.
				if dep, err := orch.MoveServiceToNode(r.Context(), srv, target); err != nil {
					item.Blockers = append(item.Blockers, strings.TrimPrefix(err.Error(), orchestrator.ErrMoveBlocked.Error()+": "))
				} else {
					item.DeploymentID = dep.ID
				}
				out = append(out, item)
			}
		}
		RespondJSON(w, http.StatusAccepted, map[string]any{"services": out})
	}
}

func handleUndrainNode(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		node, ok := nodeFromPath(w, r, orch)
		if !ok {
			return
		}
		if err := orch.SetNodeDraining(r.Context(), node, false); err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		RespondNoContent(w)
	}
}

package api

import (
	"errors"
	"net/http"

	"gettako.dev/tako/internal/orchestrator"
	"github.com/go-chi/chi/v5"
)

// externalRequest keeps what an external service has.
func externalRequest(req CreateServiceRequest) CreateServiceRequest {
	return CreateServiceRequest{
		ProjectID: req.ProjectID, NodeID: req.NodeID, Name: req.Name, Slug: req.Slug, Domains: req.Domains,
		Type: orchestrator.TypeExternal, Upstream: req.Upstream,
	}
}

// permitUpstream checks an address on the node that will use it, writes it the way it is stored, and
// answers when it cannot be used. Only admins get this far: a route can open a private network.
func permitUpstream(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, nodeID string, address *string) bool {
	if !isAdmin(r) {
		RespondError(w, http.StatusForbidden, "only an admin can connect a service outside Tako")
		return false
	}
	normalized, err := orchestrator.NormalizeUpstream(*address)
	if err == nil {
		if _, nodeErr := orch.Queries().GetNodeByID(r.Context(), nodeID); nodeErr != nil {
			RespondError(w, http.StatusBadRequest, "node not found")
			return false
		}
		*address = normalized
		err = orch.PermitUpstream(r.Context(), nodeID, normalized)
	}
	if err != nil {
		respondUpstreamError(w, err)
	}
	return err == nil
}

// needsContainers keeps a service outside Tako away from what works on containers.
func needsContainers(orch *orchestrator.Orchestrator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id")); err == nil && srv.Type == orchestrator.TypeExternal {
				RespondError(w, http.StatusConflict, orchestrator.ErrExternal.Error())
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func respondUpstreamError(w http.ResponseWriter, err error) {
	var why orchestrator.ErrUpstream
	switch status := deployErrorStatus(err); {
	case errors.As(err, &why):
		RespondError(w, http.StatusBadRequest, why.Error())
	case status == http.StatusConflict:
		RespondError(w, status, err.Error())
	default:
		RespondError(w, http.StatusBadGateway, "The node did not take the address: "+err.Error())
	}
}

// handleSetUpstream changes where an external service runs, and which node sends visitors there.
func handleSetUpstream(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		if srv.Type != orchestrator.TypeExternal {
			RespondError(w, http.StatusConflict, "this service runs in Tako, so it has no other address")
			return
		}
		var in struct {
			Upstream string `json:"upstream"`
			NodeID   string `json:"nodeId"`
		}
		if err := DecodeJSON(r, &in); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		if in.NodeID == "" {
			in.NodeID = srv.NodeID
		}
		target, err := orch.Queries().GetNodeByID(r.Context(), in.NodeID)
		if err != nil {
			RespondError(w, http.StatusBadRequest, "node not found")
			return
		}
		if target.ID != srv.NodeID && refuseDomainWithoutIngress(w, r.Context(), orch, target.ID) {
			return
		}
		address, err := orchestrator.NormalizeUpstream(in.Upstream)
		var warning string
		if err == nil {
			warning, err = orch.ChangeUpstream(r.Context(), srv, address, target)
		}
		if err != nil {
			respondUpstreamError(w, err)
			return
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action: "update_service_upstream", TargetType: "service", TargetID: srv.ID, TargetName: srv.Name,
			Metadata: map[string]any{"upstream": address, "nodeId": target.ID},
		})
		RespondJSON(w, http.StatusOK, map[string]string{"upstream": address, "nodeId": target.ID, "warning": warning})
	}
}

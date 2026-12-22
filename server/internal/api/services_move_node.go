package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

// MoveNodePreview says whether a service can move to a node and what has to change around it.
type MoveNodePreview struct {
	// Blockers are the reasons the move is refused, empty when it can go ahead.
	Blockers []string `json:"blockers"`
	// Domains compares where each domain points now with the target node.
	Domains []MoveNodeDomain `json:"domains"`
}

type MoveNodeDomain struct {
	Domain string    `json:"domain"`
	DNS    DomainDNS `json:"dns"`
}

// resolveMoveNode loads the service and the target node, or writes the error and returns false.
func resolveMoveNode(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, nodeID string) (srv db.Service, node db.Node, ok bool) {
	srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		RespondError(w, http.StatusNotFound, "service not found")
		return srv, node, false
	}
	node, err = orch.Queries().GetNodeByID(r.Context(), strings.TrimSpace(nodeID))
	if err != nil {
		RespondError(w, http.StatusNotFound, "node not found")
		return srv, node, false
	}
	if node.ID == srv.NodeID {
		RespondError(w, http.StatusBadRequest, "the service already runs on this node")
		return srv, node, false
	}
	return srv, node, true
}

// domainsAgainstNode looks up where each domain points now, compared with a node.
func domainsAgainstNode(ctx context.Context, orch *orchestrator.Orchestrator, domains []db.ServiceDomain, nodeID string) []MoveNodeDomain {
	out := make([]MoveNodeDomain, len(domains))
	ip := serviceNodeIP(ctx, orch, nodeID)
	var lookups sync.WaitGroup
	for i, d := range domains {
		lookups.Go(func() {
			out[i] = MoveNodeDomain{Domain: d.Domain, DNS: checkDomainDNS(ctx, d.Domain, ip)}
		})
	}
	lookups.Wait()
	return out
}

func handleMoveNodePreview(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, node, ok := resolveMoveNode(w, r, orch, r.URL.Query().Get("nodeId"))
		if !ok {
			return
		}
		blockers, err := orch.MoveBlockers(r.Context(), srv, node)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		domains, err := orch.Queries().ListServiceDomains(r.Context(), srv.ID)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out := MoveNodePreview{Blockers: nonNil(blockers), Domains: []MoveNodeDomain{}}
		if len(blockers) == 0 {
			out.Domains = domainsAgainstNode(r.Context(), orch, domains, node.ID)
		}
		RespondJSON(w, http.StatusOK, out)
	}
}

func handleMoveNode(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			NodeID string `json:"nodeId"`
		}
		if err := DecodeJSON(r, &req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		srv, node, ok := resolveMoveNode(w, r, orch, req.NodeID)
		if !ok {
			return
		}
		dep, err := orch.MoveServiceToNode(r.Context(), srv, node)
		if errors.Is(err, orchestrator.ErrMoveBlocked) {
			RespondError(w, http.StatusConflict, err.Error())
			return
		}
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		RespondJSON(w, http.StatusAccepted, mapDeploymentToResponse(*dep))
	}
}

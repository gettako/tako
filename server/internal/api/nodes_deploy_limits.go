package api

import (
	"net/http"

	"gettako.dev/tako/internal/orchestrator"
)

func handleGetDeployLimits(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if node, ok := fuguNode(w, r, orch); ok {
			respondDeployLimits(w, r, orch, node.ID)
		}
	}
}

func respondDeployLimits(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, nodeID string) {
	limits, err := orch.DeployLimits(r.Context(), nodeID)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	RespondJSON(w, http.StatusOK, limits)
}

// handleSetDeployLimits replaces both limits.
func handleSetDeployLimits(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		node, ok := fuguNode(w, r, orch)
		if !ok {
			return
		}
		var in struct {
			MinFreeDiskMB   *int64 `json:"minFreeDiskMb"`
			MinFreeMemoryMB *int64 `json:"minFreeMemoryMb"`
		}
		if err := DecodeJSON(r, &in); err != nil || in.MinFreeDiskMB == nil || in.MinFreeMemoryMB == nil {
			RespondError(w, http.StatusBadRequest, "minFreeDiskMb and minFreeMemoryMb are both needed, as numbers")
			return
		}
		limits := orchestrator.DeployLimits{MinFreeDiskMB: *in.MinFreeDiskMB, MinFreeMemoryMB: *in.MinFreeMemoryMB}
		if err := limits.Check(); err != nil {
			RespondError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := orch.SetDeployLimits(r.Context(), node.ID, limits); err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action: "update_deploy_limits", TargetType: "node", TargetID: node.ID, TargetName: node.Name,
			Metadata: map[string]any{"minFreeDiskMb": limits.MinFreeDiskMB, "minFreeMemoryMb": limits.MinFreeMemoryMB},
		})
		respondDeployLimits(w, r, orch, node.ID)
	}
}

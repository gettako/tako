package api

import (
	"fmt"
	"net/http"

	"gettako.dev/tako/internal/orchestrator"
)

// refuseUpdateWhileDeploying answers 409 and returns true when deployments are still running on
// nodeIDs (every node when empty) and the caller did not ask to force the update. An update
// restarts the agent, the ingress or the control plane, which would strand those deployments.
func refuseUpdateWhileDeploying(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, nodeIDs []string, force bool) bool {
	if force {
		return false
	}
	active, err := orch.ActiveDeployments(r.Context(), nodeIDs)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return true
	}
	if len(active) == 0 {
		return false
	}
	RespondJSON(w, http.StatusConflict, map[string]any{
		"error":             fmt.Sprintf("%d deployment(s) still running. Wait for them to finish, or repeat the request with force=true to update anyway.", len(active)),
		"status":            http.StatusConflict,
		"code":              "deployments_in_progress",
		"activeDeployments": active,
	})
	return true
}

func forceRequested(r *http.Request) bool {
	return r.URL.Query().Get("force") == "true"
}

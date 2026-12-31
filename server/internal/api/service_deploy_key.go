package api

import (
	"net/http"

	"gettako.dev/tako/internal/orchestrator"
)

// ServiceDeployKey has no key for a service that needs none.
type ServiceDeployKey struct {
	Key *orchestrator.DeployKey `json:"key"`
}

func handleGetServiceDeployKey(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, ok := fuguService(w, r, orch)
		if !ok {
			return
		}
		key, err := orch.ServiceDeployKey(r.Context(), srv.ID)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, ServiceDeployKey{key})
	}
}

func handleNewServiceDeployKey(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, ok := fuguService(w, r, orch)
		if !ok {
			return
		}
		if !orchestrator.IsSSHRepository(srv.Repository) {
			RespondError(w, http.StatusBadRequest, "only a repository with an SSH address, such as git@host:owner/repo.git, is read with a deploy key")
			return
		}
		key, err := orch.NewDeployKey(r.Context(), srv.ID)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action: "create_deploy_key", TargetType: "service", TargetID: srv.ID, TargetName: srv.Name,
			Metadata: map[string]any{"publicKey": key.PublicKey},
		})
		RespondJSON(w, http.StatusOK, ServiceDeployKey{key})
	}
}

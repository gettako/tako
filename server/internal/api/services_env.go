package api

import (
	"net/http"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"github.com/go-chi/chi/v5"
)

// secretMask is returned in place of every secret value. Secrets are write-only:
// no endpoint returns the stored value, and sending the mask back on save keeps
// the stored value unchanged.
const secretMask = "••••••••"

// handleListServiceEnvVars lists service environment variables. Secret values are never returned.
func handleListServiceEnvVars(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		envDB, err := orch.Queries().ListServiceEnvVars(r.Context(), id)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}

		res := make([]ServiceEnvVarResponse, 0, len(envDB))
		serviceKeyMap := make(map[string]bool, len(envDB))
		for _, ev := range envDB {
			val := ev.Value
			if ev.IsSecret == 1 {
				val = secretMask
			} else {
				val, _ = security.Decrypt(ev.Value)
			}
			serviceKeyMap[ev.Key] = true
			res = append(res, ServiceEnvVarResponse{
				ID:        ev.ID,
				Key:       ev.Key,
				Value:     val,
				IsSecret:  ev.IsSecret == 1,
				Inherited: false,
			})
		}

		if r.URL.Query().Get("include_shared") == "true" {
			if srv, errSrv := orch.Queries().GetServiceByID(r.Context(), id); errSrv == nil {
				if projEnvs, errP := orch.Queries().ListProjectEnvVars(r.Context(), srv.ProjectID); errP == nil {
					for _, pev := range projEnvs {
						if !serviceKeyMap[pev.Key] {
							val := secretMask
							if pev.IsSecret != 1 {
								val, _ = security.Decrypt(pev.Value)
							}
							res = append(res, ServiceEnvVarResponse{
								ID:        pev.ID,
								Key:       pev.Key,
								Value:     val,
								IsSecret:  pev.IsSecret == 1,
								Inherited: true,
								Source:    "project",
							})
						}
					}
				}
			}
		}

		RespondJSON(w, http.StatusOK, res)
	}
}

// handleUpdateServiceEnvVars encrypts sensitive values and saves the service environment variable list.
func handleUpdateServiceEnvVars(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		srv, err := orch.Queries().GetServiceByID(r.Context(), id)
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}

		if hasHostAccess(srv) && refuseHostAccess(w, r) {
			return
		}

		var reqVars []envVarInput
		if err := DecodeJSON(r, &reqVars); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		saved, err := saveServiceEnvVars(r.Context(), orch, id, reqVars)
		if err != nil {
			respondEnvError(w, err)
			return
		}
		res := make([]ServiceEnvVarResponse, 0, len(saved))
		for _, ev := range saved {
			res = append(res, ServiceEnvVarResponse{
				ID:       ev.ID,
				Key:      ev.Key,
				Value:    maskIfSecret(ev.Value, ev.IsSecret == 1),
				IsSecret: ev.IsSecret == 1,
			})
		}

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "update_service_env",
			TargetType: "service",
			TargetID:   srv.ID,
			TargetName: srv.Name,
			Metadata: map[string]interface{}{
				"count": len(res),
			},
		})

		redeployForEnv(w, r.Context(), orch, srv)
		RespondJSON(w, http.StatusOK, res)
	}
}

func maskIfSecret(value string, secret bool) string {
	if secret {
		return secretMask
	}
	return value
}

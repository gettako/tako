package api

import (
	"net/http"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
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

		var reqVars []struct {
			Key      string `json:"key"`
			Value    string `json:"value"`
			IsSecret bool   `json:"isSecret"`
		}
		if err := DecodeJSON(r, &reqVars); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}

		// Secrets are write-only: a secret sent back as the mask keeps its stored value.
		kept := map[string]string{}
		if existing, listErr := orch.Queries().ListServiceEnvVars(r.Context(), id); listErr == nil {
			for _, ev := range existing {
				if ev.IsSecret == 1 {
					kept[ev.Key] = ev.Value
				}
			}
		}

		// Delete existing
		_ = orch.Queries().DeleteServiceEnvVars(r.Context(), id)

		res := make([]ServiceEnvVarResponse, 0, len(reqVars))
		for _, v := range reqVars {
			if v.Key == "" {
				continue
			}
			isSec := int64(0)
			valToStore := v.Value
			if v.IsSecret {
				isSec = 1
				if old, ok := kept[v.Key]; ok && v.Value == secretMask {
					valToStore = old
				} else if enc, err := security.Encrypt(v.Value); err == nil {
					valToStore = enc
				}
			}
			ev, err := orch.Queries().CreateServiceEnvVar(r.Context(), db.CreateServiceEnvVarParams{
				ID:        "env-" + randomHexID(8),
				ServiceID: id,
				Key:       v.Key,
				Value:     valToStore,
				IsSecret:  isSec,
			})
			if err == nil {
				res = append(res, ServiceEnvVarResponse{
					ID:       ev.ID,
					Key:      ev.Key,
					Value:    maskIfSecret(v.Value, v.IsSecret),
					IsSecret: ev.IsSecret == 1,
				})
			}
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

		// Trigger env redeploy for any active/deployed service unless explicitly stopped or in maintenance.
		shouldRedeploy := false
		if srv.MaintenanceMode == 0 && srv.Status != "stopped" && srv.Status != "maintenance" {
			switch srv.Status {
			case "healthy", "unhealthy", "degraded", "running":
				shouldRedeploy = true
			default:
				if deps, depErr := orch.Queries().ListDeploymentsByService(r.Context(), id); depErr == nil {
					for _, d := range deps {
						if d.Status == "live" || d.Status == "healthy" {
							shouldRedeploy = true
							break
						}
					}
				}
			}
		}

		redeployTriggered := false
		if shouldRedeploy {
			if _, depErr := orch.TriggerEnvRedeploy(r.Context(), id); depErr == nil {
				redeployTriggered = true
			}
		}
		if redeployTriggered {
			w.Header().Set("X-Tako-Redeploy-Triggered", "true")
		} else {
			w.Header().Set("X-Tako-Redeploy-Triggered", "false")
		}

		RespondJSON(w, http.StatusOK, res)
	}
}

func maskIfSecret(value string, secret bool) string {
	if secret {
		return secretMask
	}
	return value
}

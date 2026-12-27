package api

import (
	"net/http"

	"gettako.dev/tako/internal/orchestrator"
)

func handleGetServiceRateLimit(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, ok := fuguService(w, r, orch)
		if !ok {
			return
		}
		limit, err := orch.RateLimit(r.Context(), srv.ID)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, limit)
	}
}

func handleSetServiceRateLimit(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, ok := fuguService(w, r, orch)
		if !ok {
			return
		}
		if srv.Type == "database" {
			RespondError(w, http.StatusBadRequest, "a database has no web requests to limit")
			return
		}
		var limit orchestrator.RateLimit
		if err := DecodeJSON(r, &limit); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		if err := limit.Check(); err != nil {
			RespondError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := orch.SetRateLimit(r.Context(), srv, limit); err != nil {
			RespondError(w, http.StatusBadGateway, "Nothing was changed: "+err.Error())
			return
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action: "update_service_rate_limit", TargetType: "service", TargetID: srv.ID, TargetName: srv.Name,
			Metadata: map[string]any{"average": limit.Average, "burst": limit.Burst},
		})
		RespondJSON(w, http.StatusOK, limit)
	}
}

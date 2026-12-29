package api

import (
	"database/sql"
	"errors"
	"net/http"

	"gettako.dev/tako/internal/orchestrator"
	"github.com/go-chi/chi/v5"
)

func handleMaintenanceBypasses(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if _, err := orch.Queries().GetServiceByID(r.Context(), id); err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		links, err := orch.MaintenanceBypasses(r.Context(), id)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "could not list maintenance links")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		RespondJSON(w, http.StatusOK, links)
	}
}

func handleCreateMaintenanceBypass(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			DomainID string `json:"domainId"`
		}
		if err := DecodeJSON(r, &req); err != nil || req.DomainID == "" {
			RespondError(w, http.StatusBadRequest, "domainId is required")
			return
		}
		srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		link, err := orch.CreateMaintenanceBypass(r.Context(), srv, req.DomainID)
		if errors.Is(err, orchestrator.ErrMaintenanceBypassUnavailable) {
			RespondError(w, http.StatusConflict, err.Error())
			return
		}
		if err != nil {
			RespondError(w, http.StatusBadGateway, err.Error())
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		RespondJSON(w, http.StatusCreated, link)
	}
}

func handleRevokeMaintenanceBypass(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		err = orch.RevokeMaintenanceBypass(r.Context(), srv, chi.URLParam(r, "linkId"))
		if errors.Is(err, sql.ErrNoRows) {
			RespondError(w, http.StatusNotFound, "maintenance link not found")
			return
		}
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

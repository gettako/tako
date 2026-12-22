package api

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
)

// ServiceHealthHistory is how a service has been over the last seven days.
type ServiceHealthHistory struct {
	// Uptime24h and Uptime7d are percentages, absent while there is nothing to measure.
	Uptime24h *float64 `json:"uptime24h,omitempty"`
	Uptime7d  *float64 `json:"uptime7d,omitempty"`
	// Changes are oldest first and start with the state at the beginning of the seven days.
	Changes []orchestrator.HealthChange `json:"changes"`
}

func handleServiceHealthHistory(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		now := time.Now().UTC()
		changes, err := orch.HealthHistory(r.Context(), srv.ID, now.Add(-orchestrator.HealthWindow))
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, ServiceHealthHistory{
			Uptime24h: orchestrator.Uptime(changes, now.Add(-24*time.Hour), now),
			Uptime7d:  orchestrator.Uptime(changes, now.Add(-orchestrator.HealthWindow), now),
			Changes:   changes,
		})
	}
}

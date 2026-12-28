package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
)

// handleListComposeVolumes lists what the containers of a Compose service really mount, which can
// differ from its Compose file.
func handleListComposeVolumes(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		if !orchestrator.IsCompose(srv) {
			RespondError(w, http.StatusBadRequest, "only a Compose service has these volumes")
			return
		}
		volumes, err := orch.ComposeVolumes(r.Context(), srv)
		if err != nil {
			RespondError(w, http.StatusBadGateway, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, volumes)
	}
}

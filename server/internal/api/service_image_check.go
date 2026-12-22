package api

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
)

// handleCheckServiceImage compares a service's running image with its registry. A check that could
// not be made is a normal answer that carries the reason, so the console can show it.
func handleCheckServiceImage(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		check, err := orch.CheckServiceImage(r.Context(), srv)
		switch {
		case errors.Is(err, orchestrator.ErrNoImageCheck), errors.Is(err, orchestrator.ErrImagePinned):
			RespondError(w, http.StatusBadRequest, err.Error())
		case err != nil:
			RespondError(w, http.StatusInternalServerError, "could not save the check: "+err.Error())
		default:
			RespondJSON(w, http.StatusOK, check)
		}
	}
}

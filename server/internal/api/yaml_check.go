package api

import (
	"net/http"

	"gettako.dev/tako/internal/orchestrator"
	"github.com/go-chi/chi/v5"
)

// CheckYAMLRequest is the text of an editor, checked by the rules of its save.
type CheckYAMLRequest struct {
	// Kind is compose or traefik.
	Kind    string `json:"kind"`
	Name    string `json:"name,omitempty"` // of a Traefik file
	Content string `json:"content"`
}

// POST /api/v1/yaml/check names the first mistake in the text of an editor, with its line. Nothing is
// saved, and the rules are those of the save, so one that passes here is not refused there.
func registerYAMLRoutes(r chi.Router) {
	r.Post("/yaml/check", func(w http.ResponseWriter, r *http.Request) {
		var req CheckYAMLRequest
		if err := DecodeJSON(r, &req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		if len(req.Content) > 512*1024 {
			RespondError(w, http.StatusBadRequest, "file size exceeds maximum allowed limit (512KB)")
			return
		}
		var err error
		switch req.Kind {
		case "compose":
			err = orchestrator.ValidateComposeFile(req.Content)
		case "traefik":
			err = checkTraefikYAML(req.Name, req.Content)
		default:
			RespondError(w, http.StatusBadRequest, "kind must be compose or traefik")
			return
		}
		if err != nil {
			RespondError(w, http.StatusBadRequest, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, map[string]bool{"valid": true})
	})
}

package api

import (
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
)

// A pasted licence or list is far smaller.
const maxTakoProBody = 4 << 20

func registerTakoProRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Get("/fugu/pro", handleGetTakoPro(orch))
	r.Get("/fugu/pro/api/{path}", handleAskTakoPro(orch))
	r.Group(func(r chi.Router) {
		r.Use(RequireAdmin)
		r.Post("/fugu/pro", handleInstallTakoPro(orch))
		r.Delete("/fugu/pro", handleRemoveTakoPro(orch))
		r.Post("/fugu/pro/api/{path}", handleAskTakoPro(orch))
		r.Put("/fugu/pro/api/{path}", handleAskTakoPro(orch))
	})
}

func respondTakoPro(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, code int) {
	p, err := orch.TakoPro(r.Context())
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	RespondJSON(w, code, p)
}

func handleGetTakoPro(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { respondTakoPro(w, r, orch, http.StatusOK) }
}

func handleInstallTakoPro(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := orch.InstallTakoPro(r.Context()); err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		auditFugu(r, orch, "install_tako_pro", "cluster", "tako-pro", "Tako Pro", nil)
		respondTakoPro(w, r, orch, http.StatusAccepted)
	}
}

func handleRemoveTakoPro(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		purge := r.URL.Query().Get("purge") == "true"
		if err := orch.RemoveTakoPro(r.Context(), purge); err != nil {
			RespondError(w, http.StatusBadGateway, "Tako Pro was not removed: "+err.Error())
			return
		}
		auditFugu(r, orch, "remove_tako_pro", "cluster", "tako-pro", "Tako Pro", map[string]any{"purge": purge})
		respondTakoPro(w, r, orch, http.StatusOK)
	}
}

// handleAskTakoPro passes everything below /fugu/pro/api on, so a new version of Tako Pro needs no
// new version of Tako.
func handleAskTakoPro(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path := "/api/" + chi.URLParam(r, "path")
		if r.URL.RawQuery != "" {
			path += "?" + r.URL.RawQuery
		}
		res, err := orch.AskTakoPro(r.Context(), r.Method, path, http.MaxBytesReader(w, r.Body, maxTakoProBody))
		if errors.Is(err, orchestrator.ErrNoTakoPro) {
			RespondError(w, http.StatusNotFound, err.Error())
			return
		}
		if err != nil {
			RespondError(w, http.StatusBadGateway, err.Error())
			return
		}
		defer res.Body.Close()
		if r.Method != http.MethodGet && res.StatusCode < 300 {
			auditFugu(r, orch, "update_tako_pro", "cluster", "tako-pro", "Tako Pro", map[string]any{"change": chi.URLParam(r, "path")})
		}
		for _, name := range []string{"Content-Type", "Content-Disposition"} {
			if v := res.Header.Get(name); v != "" {
				w.Header().Set(name, v)
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(res.StatusCode)
		_, _ = io.Copy(w, res.Body)
	}
}

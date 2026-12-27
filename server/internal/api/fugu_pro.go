package api

import (
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
)

// A pasted licence or list is far smaller.
const maxFuguProBody = 4 << 20

func registerFuguProRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Get("/fugu/pro", handleGetFuguPro(orch))
	r.Get("/fugu/pro/api/{path}", handleAskFuguPro(orch))
	r.Group(func(r chi.Router) {
		r.Use(RequireAdmin)
		r.Post("/fugu/pro", handleInstallFuguPro(orch))
		r.Delete("/fugu/pro", handleRemoveFuguPro(orch))
		r.Post("/fugu/pro/api/{path}", handleAskFuguPro(orch))
		r.Put("/fugu/pro/api/{path}", handleAskFuguPro(orch))
	})
}

func respondFuguPro(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, code int) {
	p, err := orch.FuguPro(r.Context())
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	RespondJSON(w, code, p)
}

func handleGetFuguPro(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { respondFuguPro(w, r, orch, http.StatusOK) }
}

func handleInstallFuguPro(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := orch.InstallFuguPro(r.Context()); err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		auditFugu(r, orch, "install_fugu_pro", "cluster", "fugu-pro", "Tako Pro", nil)
		respondFuguPro(w, r, orch, http.StatusAccepted)
	}
}

func handleRemoveFuguPro(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		purge := r.URL.Query().Get("purge") == "true"
		if err := orch.RemoveFuguPro(r.Context(), purge); err != nil {
			RespondError(w, http.StatusBadGateway, "Tako Pro was not removed: "+err.Error())
			return
		}
		auditFugu(r, orch, "remove_fugu_pro", "cluster", "fugu-pro", "Tako Pro", map[string]any{"purge": purge})
		respondFuguPro(w, r, orch, http.StatusOK)
	}
}

// handleAskFuguPro passes everything below /fugu/pro/api on, so a new version of Tako Pro needs no
// new version of Tako.
func handleAskFuguPro(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path := "/api/" + chi.URLParam(r, "path")
		if r.URL.RawQuery != "" {
			path += "?" + r.URL.RawQuery
		}
		res, err := orch.AskFuguPro(r.Context(), r.Method, path, http.MaxBytesReader(w, r.Body, maxFuguProBody))
		if errors.Is(err, orchestrator.ErrNoFuguPro) {
			RespondError(w, http.StatusNotFound, err.Error())
			return
		}
		if err != nil {
			RespondError(w, http.StatusBadGateway, err.Error())
			return
		}
		defer res.Body.Close()
		if r.Method != http.MethodGet && res.StatusCode < 300 {
			auditFugu(r, orch, "update_fugu_pro", "cluster", "fugu-pro", "Tako Pro", map[string]any{"change": chi.URLParam(r, "path")})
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

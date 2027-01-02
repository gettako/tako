package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
)

// A pasted license or list is far smaller.
const maxTakoProBody = 4 << 20

func registerTakoProRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Get("/fugu/pro", handleGetTakoPro(orch))
	r.Get("/fugu/pro/api/{path}", handleAskTakoPro(orch))
	r.Group(func(r chi.Router) {
		r.Use(RequireAdmin)
		r.Get("/fugu/pro/api/pages", handleAskTakoPro(orch))    // names the mail account
		r.Get("/fugu/pro/api/mailings", handleAskTakoPro(orch)) // names who gets the reports
		r.Put("/fugu/pro/api/page", handleSaveStatusPage(orch))
		r.Post("/fugu/pro", handleInstallTakoPro(orch))
		r.Post("/fugu/pro/update", handleUpdateTakoPro(orch))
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
	return func(w http.ResponseWriter, r *http.Request) {
		orch.CheckTakoProUpdate(r.Context())
		respondTakoPro(w, r, orch, http.StatusOK)
	}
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

func handleUpdateTakoPro(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := orch.UpdateTakoPro(r.Context()); err != nil {
			respondAddonError(w, err)
			return
		}
		auditFugu(r, orch, "upgrade_tako_pro", "cluster", "tako-pro", "Tako Pro", nil)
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

// handleSaveStatusPage lets only a page through that visitors can reach.
func handleSaveStatusPage(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if refuseDomainWithoutIngress(w, r.Context(), orch, orch.MasterNodeID()) {
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxTakoProBody))
		var page struct {
			Domain   string `json:"domain"`
			Password string `json:"password"`
		}
		if err != nil || json.Unmarshal(raw, &page) != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		domain := strings.ToLower(strings.TrimSpace(page.Domain))
		if reason := orchestrator.WhyNoCertificate(domain); reason != "" {
			RespondError(w, http.StatusBadRequest, "a status page needs HTTPS, and no certificate can be issued for "+domain)
			return
		}
		taken, err := orch.IsDomainTaken(r.Context(), domain)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if taken {
			RespondError(w, http.StatusConflict, domain+" already belongs to a service or the console")
			return
		}
		if page.Password != "" {
			// An older one ignores the password, and everybody could open the page.
			isOld, err := orch.IsTakoProTooOldFor(r.Context(), "page-password")
			if errors.Is(err, orchestrator.ErrNoTakoPro) {
				RespondError(w, http.StatusNotFound, err.Error())
				return
			}
			if err != nil {
				RespondError(w, http.StatusBadGateway, err.Error())
				return
			}
			if isOld {
				RespondError(w, http.StatusConflict, "this Tako Pro is too old for a password, so the page was not saved")
				return
			}
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		askTakoPro(w, r, orch, "page")
	}
}

// handleAskTakoPro passes everything below /fugu/pro/api on, so a new version of Tako Pro needs no
// new version of Tako.
func handleAskTakoPro(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		askTakoPro(w, r, orch, strings.TrimPrefix(r.URL.Path[strings.LastIndex(r.URL.Path, "/"):], "/"))
	}
}

func askTakoPro(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, name string) {
	path := "/api/" + name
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
		auditFugu(r, orch, "update_tako_pro", "cluster", "tako-pro", "Tako Pro", map[string]any{"change": name})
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

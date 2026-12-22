package api

import (
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/favicon"
	"gettako.dev/tako/internal/orchestrator"
)

const maxLogoUpload = 1 << 20

func handleGetServiceIcon(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var contentType string
		var data []byte
		var version int64
		err := orch.DB().QueryRowContext(r.Context(),
			"SELECT content_type, data, updated_at FROM service_icons WHERE service_id = ? ORDER BY source DESC LIMIT 1",
			chi.URLParam(r, "id")).Scan(&contentType, &data, &version)
		if errors.Is(err, sql.ErrNoRows) {
			RespondError(w, http.StatusNotFound, "the service has no icon")
			return
		}
		if err != nil {
			RespondError(w, http.StatusInternalServerError, "could not read the icon")
			return
		}
		// Someone else drew this. Opened on its own an SVG is a document, so it gets no scripts, no
		// requests and no origin.
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, max-age=86400")
		etag := `"` + strconv.FormatInt(version, 10) + `"`
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(data)
	}
}

func handleUploadServiceIcon(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return changeServiceIcon(orch, "upload_service_icon", func(w http.ResponseWriter, r *http.Request, id string) (int, error) {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxLogoUpload))
		if err != nil {
			return http.StatusRequestEntityTooLarge, errors.New("the logo must be at most 1 MB")
		}
		data, contentType, err := favicon.NormalizeLogo(raw)
		if err != nil {
			return http.StatusBadRequest, err
		}
		return http.StatusInternalServerError, orch.SaveServiceIcon(r.Context(), id, orchestrator.IconUpload, "", contentType, data)
	})
}

func handleResetServiceIcon(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return changeServiceIcon(orch, "reset_service_icon", func(_ http.ResponseWriter, r *http.Request, id string) (int, error) {
		_, err := orch.DB().ExecContext(r.Context(), "DELETE FROM service_icons WHERE service_id = ? AND source = ?", id, orchestrator.IconUpload)
		return http.StatusInternalServerError, err
	})
}

func handleRefreshServiceIcon(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return changeServiceIcon(orch, "refresh_service_icon", func(_ http.ResponseWriter, r *http.Request, id string) (int, error) {
		err := orch.RefreshServiceIcon(r.Context(), id)
		if errors.Is(err, orchestrator.ErrNoIconDomain) {
			return http.StatusConflict, err
		}
		return http.StatusBadGateway, err
	})
}

// changeServiceIcon runs change and answers with the icon now in use, null when there is none.
// The status change returns is used only with an error.
func changeServiceIcon(orch *orchestrator.Orchestrator, action string, change func(http.ResponseWriter, *http.Request, string) (int, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		if status, err := change(w, r, srv.ID); err != nil {
			RespondError(w, status, err.Error())
			return
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action: action, TargetType: "service", TargetID: srv.ID, TargetName: srv.Name,
		})
		RespondJSON(w, http.StatusOK, map[string]any{"icon": orch.ServiceIcons(r.Context())[srv.ID]})
	}
}

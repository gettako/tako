package api

import (
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
)

// maxServiceNotesChars bounds an operator note so it stays a note, not a document store.
const maxServiceNotesChars = 4000

type serviceOps struct {
	Pinned bool
	Notes  string
}

// loadServiceOps returns the pin state and note of every service that has either.
func loadServiceOps(r *http.Request, orch *orchestrator.Orchestrator) map[string]serviceOps {
	out := map[string]serviceOps{}
	rows, err := orch.DB().QueryContext(r.Context(), `SELECT service_id, pinned, notes FROM service_ops`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var pinned int
		var o serviceOps
		if rows.Scan(&id, &pinned, &o.Notes) == nil {
			o.Pinned = pinned != 0
			out[id] = o
		}
	}
	return out
}

func applyServiceOps(resp *ServiceResponse, ops map[string]serviceOps) {
	o := ops[resp.ID]
	resp.Pinned = o.Pinned
	resp.Notes = o.Notes
}

// pinnedFirst moves pinned services to the front, keeping the existing order within each group.
func pinnedFirst(list []ServiceResponse) {
	sort.SliceStable(list, func(i, j int) bool { return list[i].Pinned && !list[j].Pinned })
}

type updateServiceOpsRequest struct {
	Pinned *bool   `json:"pinned"`
	Notes  *string `json:"notes"`
}

// handleUpdateServiceOps sets the pin state and/or the note of a service. Only the fields that
// are sent change.
func handleUpdateServiceOps(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		srv, err := orch.Queries().GetServiceByID(r.Context(), id)
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		var req updateServiceOpsRequest
		if err := DecodeJSON(r, &req); err != nil || (req.Pinned == nil && req.Notes == nil) {
			RespondError(w, http.StatusBadRequest, "send pinned and/or notes")
			return
		}
		if req.Notes != nil {
			n := strings.TrimSpace(*req.Notes)
			if utf8.RuneCountInString(n) > maxServiceNotesChars {
				RespondError(w, http.StatusBadRequest, "notes are limited to 4000 characters")
				return
			}
			req.Notes = &n
		}

		cur := loadServiceOps(r, orch)[id]
		if req.Pinned != nil {
			cur.Pinned = *req.Pinned
		}
		if req.Notes != nil {
			cur.Notes = *req.Notes
		}
		pinned := 0
		if cur.Pinned {
			pinned = 1
		}
		if _, err := orch.DB().ExecContext(r.Context(), `
			INSERT INTO service_ops (service_id, pinned, notes) VALUES (?, ?, ?)
			ON CONFLICT(service_id) DO UPDATE SET pinned = excluded.pinned, notes = excluded.notes, updated_at = CURRENT_TIMESTAMP`,
			id, pinned, cur.Notes); err != nil {
			RespondError(w, http.StatusInternalServerError, "could not save: "+err.Error())
			return
		}

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "update_service_ops",
			TargetType: "service",
			TargetID:   id,
			TargetName: srv.Name,
			IPAddress:  extractRequestIP(r),
		})
		RespondJSON(w, http.StatusOK, map[string]any{"pinned": cur.Pinned, "notes": cur.Notes})
	}
}

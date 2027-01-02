package api

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
)

// FuguSharing is whether the services share their bans, and the ones they share now.
type FuguSharing struct {
	orchestrator.FuguSharing
	// YourAddress is missing when it is private, as such a ban is never shared.
	YourAddress string                       `json:"yourAddress,omitempty"`
	Bans        []orchestrator.FuguSharedBan `json:"bans"`
}

func handleGetFuguSharing(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sharing, err := orch.FuguSharing(r.Context())
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		bans, err := orch.SharedFuguBans(r.Context())
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out := FuguSharing{FuguSharing: sharing, Bans: bans}
		if own := extractRequestIP(r); isPublicIP(own) {
			out.YourAddress = own
		}
		RespondJSON(w, http.StatusOK, out)
	}
}

// handleSetFuguSharing keeps the addresses out of the audit log, as they can belong to a person.
func handleSetFuguSharing(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in orchestrator.FuguSharing
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		if !savedInFugu(w, true, orch.SetFuguSharing(r.Context(), in)) {
			return
		}
		auditFugu(r, orch, "set_fugu_sharing", "settings", "fugu", "Fugu", map[string]any{"enabled": in.Enabled, "except": len(in.Except)})
		respondFuguChange(w, r, orch, handleGetFuguSharing(orch))
	}
}

func handleLiftSharedFuguBan(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "ban")
		if found, err := orch.LiftSharedFuguBan(r.Context(), id); savedInFugu(w, found, err) {
			auditFugu(r, orch, "lift_shared_fugu_ban", "settings", "fugu", "Fugu", map[string]any{"ban": id})
			respondFuguChange(w, r, orch, handleGetFuguSharing(orch))
		}
	}
}

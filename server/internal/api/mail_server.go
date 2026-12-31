package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"gettako.dev/tako/internal/orchestrator"
)

// shownMailServer is the mail server without its password. The host is empty when email is off.
type shownMailServer struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	From        string `json:"from"`
	HasPassword bool   `json:"hasPassword"`
}

func handleGetMailServer(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, err := orch.MailServer(r.Context())
		if s == nil && err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if s == nil {
			s = &orchestrator.MailServer{}
		}
		RespondJSON(w, http.StatusOK, shownMailServer{s.Host, s.Port, s.User, s.From, s.Password != ""})
	}
}

func handleSaveMailServer(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var s orchestrator.MailServer
		if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		if err := orch.SaveMailServer(r.Context(), s); err != nil {
			code := http.StatusInternalServerError
			if _, ok := errors.AsType[orchestrator.ErrMailServer](err); ok {
				code = http.StatusBadRequest
			}
			RespondError(w, code, err.Error())
			return
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "update_setting",
			TargetType: "settings",
			TargetID:   "mail_server",
			TargetName: "mail_server",
		})
		handleGetMailServer(orch)(w, r)
	}
}

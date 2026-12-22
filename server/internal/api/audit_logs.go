package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

// AuditActorResponse represents the user account that performed the audited operation.
type AuditActorResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

// AuditLogResponse describes an audited administrative action, target entity, and client IP.
type AuditLogResponse struct {
	ID         string                 `json:"id"`
	Actor      AuditActorResponse     `json:"actor"`
	Action     string                 `json:"action"`
	TargetType string                 `json:"targetType"`
	TargetID   string                 `json:"targetId"`
	TargetName string                 `json:"targetName"`
	Metadata   map[string]interface{} `json:"metadata,omitempty"`
	IPAddress  string                 `json:"ipAddress"`
	Timestamp  string                 `json:"timestamp"`
	Category   string                 `json:"category"` // deployment, node, project, security or config
	Status     string                 `json:"status"`   // success or failure
}

// auditCategory groups entries by what they changed. Entries the console wrote itself, before only
// the server could, have the category as their target type.
func auditCategory(targetType string) string {
	switch targetType {
	case "service", "deployment":
		return "deployment"
	case "node", "project", "security":
		return targetType
	case "user", "user_security", "user_session":
		return "security"
	default:
		return "config"
	}
}

// auditStatus reads the outcome out of the metadata: failed actions carry an error, and the entries
// the console wrote a status.
func auditStatus(meta map[string]interface{}) string {
	if _, failed := meta["error"]; failed || meta["status"] == "failure" {
		return "failure"
	}
	return "success"
}

// mapAuditLogToResponse converts a db.AuditLog model into a formatted API response.
func mapAuditLogToResponse(log db.AuditLog, avatars map[string]int64) AuditLogResponse {
	var meta map[string]interface{}
	if log.Metadata != "" {
		_ = json.Unmarshal([]byte(log.Metadata), &meta)
	}
	if meta == nil {
		meta = make(map[string]interface{})
	}

	// Only an uploaded avatar is linked; otherwise the console draws initials.
	avatarURL := ""
	if v, ok := avatars[log.ActorID]; ok && log.ActorID != "" {
		avatarURL = avatarPath(log.ActorID, v)
	}

	return AuditLogResponse{
		ID: log.ID,
		Actor: AuditActorResponse{
			ID:        log.ActorID,
			Name:      log.ActorName,
			Email:     log.ActorEmail,
			AvatarURL: avatarURL,
		},
		Action:     log.Action,
		TargetType: log.TargetType,
		TargetID:   log.TargetID,
		TargetName: log.TargetName,
		Metadata:   meta,
		IPAddress:  strings.TrimSpace(log.IpAddress),
		Timestamp:  log.Timestamp.Format("2006-01-02T15:04:05Z07:00"),
		Category:   auditCategory(log.TargetType),
		Status:     auditStatus(meta),
	}
}

func registerAuditLogRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Route("/audit-logs", func(r chi.Router) {
		r.Get("/", func(w http.ResponseWriter, r *http.Request) {
			limit := int64(50)
			offset := int64(0)

			if lStr := r.URL.Query().Get("limit"); lStr != "" {
				if parsed, err := strconv.ParseInt(lStr, 10, 64); err == nil && parsed > 0 {
					limit = parsed
					if limit > 200 {
						limit = 200
					}
				}
			}

			if oStr := r.URL.Query().Get("offset"); oStr != "" {
				if parsed, err := strconv.ParseInt(oStr, 10, 64); err == nil && parsed >= 0 {
					offset = parsed
				}
			}

			logs, err := orch.Queries().ListAuditLogs(r.Context(), db.ListAuditLogsParams{
				Limit:  limit,
				Offset: offset,
			})
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}

			resp := make([]AuditLogResponse, 0, len(logs))
			avatars := avatarVersions(r.Context(), orch.DB())
			for _, l := range logs {
				resp = append(resp, mapAuditLogToResponse(l, avatars))
			}

			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
		})
	})
}

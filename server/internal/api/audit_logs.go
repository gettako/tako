package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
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

// userActor is true for entries of a signed-in user. The others are ids the server gives to its own
// work.
const userActor = "actor_id NOT IN ('', 'system', 'github', 'cli', 'anonymous')"

const agentActor = "instr(lower(COALESCE(NULLIF(actor_name, ''), actor_email)), 'agent') > 0"

// auditFilters are the conditions behind each filter. The categories and outcomes match
// auditCategory and auditStatus.
var auditFilters = map[string]map[string]string{
	"category": {
		"deployment": "target_type IN ('service', 'deployment')",
		"node":       "target_type = 'node'",
		"project":    "target_type = 'project'",
		"security":   "target_type IN ('security', 'user', 'user_security', 'user_session')",
		"config": "target_type NOT IN ('service', 'deployment', 'node', 'project', " +
			"'security', 'user', 'user_security', 'user_session')",
	},
	"actorType": {
		"user":   userActor,
		"agent":  "NOT (" + userActor + ") AND " + agentActor,
		"system": "NOT (" + userActor + ") AND NOT (" + agentActor + ")",
	},
	"status": {
		"failure": auditFailed,
		"success": "NOT (" + auditFailed + ")",
	},
}

const auditFailed = `CASE WHEN json_valid(metadata)
	THEN json_type(metadata, '$.error') IS NOT NULL OR json_extract(metadata, '$.status') IS 'failure'
	ELSE 0 END`

// auditWhere turns the filters of a request into a WHERE clause.
func auditWhere(query url.Values) (string, []any, error) {
	where := []string{"1"}
	var args []any
	for _, name := range []string{"category", "actorType", "status"} {
		value := query.Get(name)
		if value == "" {
			continue
		}
		condition, ok := auditFilters[name][value]
		if !ok {
			return "", nil, fmt.Errorf("unknown %s %q", name, value)
		}
		where = append(where, "("+condition+")")
	}
	if actor := query.Get("actorId"); actor != "" {
		where = append(where, "actor_id = ?")
		args = append(args, actor)
	}
	if search := strings.TrimSpace(query.Get("search")); search != "" {
		where = append(where, `instr(lower(action || char(10) || replace(action, '_', ' ') || char(10) || target_name || char(10) || target_id || char(10) ||
			target_type || char(10) || actor_name || char(10) || actor_email || char(10) || metadata), lower(?)) > 0`)
		args = append(args, search)
	}
	return strings.Join(where, " AND "), args, nil
}

func listAuditLogs(ctx context.Context, conn *sql.DB, where string, args []any, limit, offset int64) ([]db.AuditLog, error) {
	rows, err := conn.QueryContext(ctx, `SELECT id, actor_id, actor_name, actor_email, action, target_type,
		target_id, target_name, metadata, ip_address, timestamp FROM audit_logs WHERE `+where+`
		ORDER BY timestamp DESC, rowid DESC, id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var logs []db.AuditLog
	for rows.Next() {
		var l db.AuditLog
		if err := rows.Scan(&l.ID, &l.ActorID, &l.ActorName, &l.ActorEmail, &l.Action, &l.TargetType,
			&l.TargetID, &l.TargetName, &l.Metadata, &l.IpAddress, &l.Timestamp); err != nil {
			return nil, err
		}
		logs = append(logs, l)
	}
	return logs, rows.Err()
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

			where, args, err := auditWhere(r.URL.Query())
			if err != nil {
				RespondError(w, http.StatusBadRequest, err.Error())
				return
			}
			logs, err := listAuditLogs(r.Context(), orch.DB(), where, args, limit, offset)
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

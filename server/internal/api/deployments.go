package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
)

// DeploymentResponse is the camelCase representation consumed by the console.
type DeploymentResponse struct {
	ID            string          `json:"id"`
	ServiceID     string          `json:"serviceId"`
	ServiceName   string          `json:"serviceName,omitempty"`
	ServiceSlug   string          `json:"serviceSlug,omitempty"`
	ProjectID     string          `json:"projectId,omitempty"`
	ProjectName   string          `json:"projectName,omitempty"`
	NodeID        string          `json:"nodeId,omitempty"`
	NodeName      string          `json:"nodeName,omitempty"`
	CommitHash    string          `json:"commitHash"`
	CommitMessage string          `json:"commitMessage"`
	Branch        string          `json:"branch"`
	Author        string          `json:"author"`
	Status        string          `json:"status"`
	URL           string          `json:"url"`
	Steps         json.RawMessage `json:"steps"`
	Logs          string          `json:"logs,omitempty"`
	DurationMS    int64           `json:"durationMs"`
	StartedAt     string          `json:"startedAt"`
	FinishedAt    string          `json:"finishedAt,omitempty"`
	CreatedAt     string          `json:"createdAt"`
}

// mapDeploymentToResponse converts a database Deployment record into a JSON-friendly response struct.
func mapDeploymentToResponse(d db.Deployment) DeploymentResponse {
	steps := json.RawMessage(d.Steps)
	if len(steps) == 0 || !json.Valid(steps) {
		steps = json.RawMessage("[]")
	}
	finishedAt := ""
	if d.FinishedAt.Valid {
		finishedAt = d.FinishedAt.Time.UTC().Format(time.RFC3339)
	}
	return DeploymentResponse{
		ID:            d.ID,
		ServiceID:     d.ServiceID,
		CommitHash:    d.CommitHash,
		CommitMessage: d.CommitMessage,
		Branch:        d.Branch,
		Author:        d.Author,
		Status:        d.Status,
		URL:           d.Url,
		Steps:         steps,
		Logs:          d.Logs,
		DurationMS:    d.DurationMs,
		StartedAt:     d.StartedAt.UTC().Format(time.RFC3339),
		FinishedAt:    finishedAt,
		CreatedAt:     d.CreatedAt.UTC().Format(time.RFC3339),
	}
}

// lastStepLogs keeps only the last line of each step. The steps repeat the whole log, and a list needs
// just what each step did last.
func lastStepLogs(steps string) string {
	var parsed []orchestrator.DeploymentStepJSON
	if json.Unmarshal([]byte(steps), &parsed) != nil {
		return steps
	}
	for i, step := range parsed {
		if len(step.Logs) > 1 {
			parsed[i].Logs = step.Logs[len(step.Logs)-1:]
		}
	}
	short, err := json.Marshal(parsed)
	if err != nil {
		return steps
	}
	return string(short)
}

// deploymentPage reads limit and offset: 10 by default, at most 200.
func deploymentPage(r *http.Request) (limit, offset int) {
	limit = 10
	if n, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit"))); err == nil && n > 0 {
		limit = min(n, 200)
	}
	if n, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("offset"))); err == nil && n > 0 {
		offset = n
	}
	return limit, offset
}

// mapDeploymentListRow maps a queried joined deployment row to a DeploymentResponse.
func mapDeploymentListRow(row db.ListDeploymentsWithServiceByServiceRow) DeploymentResponse {
	resp := mapDeploymentToResponse(db.Deployment{
		ID:            row.ID,
		ServiceID:     row.ServiceID,
		CommitHash:    row.CommitHash,
		CommitMessage: row.CommitMessage,
		Branch:        row.Branch,
		Author:        row.Author,
		Status:        row.Status,
		Url:           row.Url,
		Steps:         row.Steps,
		Logs:          row.Logs,
		DurationMs:    row.DurationMs,
		StartedAt:     row.StartedAt,
		FinishedAt:    row.FinishedAt,
		CreatedAt:     row.CreatedAt,
	})
	resp.ServiceName = row.ServiceName
	return resp
}

// mapRecentDeploymentRow converts a recent deployments query row into a DeploymentResponse.
func mapRecentDeploymentRow(row db.ListRecentDeploymentsRow) DeploymentResponse {
	resp := mapDeploymentToResponse(db.Deployment{
		ID:            row.ID,
		ServiceID:     row.ServiceID,
		CommitHash:    row.CommitHash,
		CommitMessage: row.CommitMessage,
		Branch:        row.Branch,
		Author:        row.Author,
		Status:        row.Status,
		Url:           row.Url,
		Steps:         row.Steps,
		Logs:          row.Logs,
		DurationMs:    row.DurationMs,
		StartedAt:     row.StartedAt,
		FinishedAt:    row.FinishedAt,
		CreatedAt:     row.CreatedAt,
	})
	resp.ServiceName = row.ServiceName
	return resp
}

// queryEnrichedDeployments returns deployments joined with service, project, and node metadata,
// without their logs.
func queryEnrichedDeployments(ctx context.Context, orch *orchestrator.Orchestrator, serviceID string, statuses []string, limit, offset int, queueOrder bool) ([]DeploymentResponse, error) {
	var where []string
	var args []any

	if serviceID != "" {
		where = append(where, "d.service_id = ?")
		args = append(args, serviceID)
	}
	if len(statuses) > 0 {
		placeholders := make([]string, len(statuses))
		for i, st := range statuses {
			placeholders[i] = "?"
			args = append(args, st)
		}
		where = append(where, fmt.Sprintf("d.status IN (%s)", strings.Join(placeholders, ",")))
	}

	query := `
		SELECT
			d.id, d.service_id, COALESCE(s.name, '') as service_name, COALESCE(s.slug, '') as service_slug,
			COALESCE(s.project_id, '') as project_id, COALESCE(p.name, '') as project_name,
			COALESCE(s.node_id, '') as node_id, COALESCE(n.name, '') as node_name,
			d.commit_hash, d.commit_message, d.branch, d.author,
			d.status, d.url, d.steps, d.duration_ms,
			d.started_at, d.finished_at, d.created_at
		FROM deployments d
		LEFT JOIN services s ON d.service_id = s.id
		LEFT JOIN projects p ON s.project_id = p.id
		LEFT JOIN nodes n ON s.node_id = n.id`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	if queueOrder {
		query += " ORDER BY CASE WHEN d.status IN ('building', 'deploying') THEN 0 ELSE 1 END ASC, d.created_at ASC, d.rowid ASC"
	} else {
		query += " ORDER BY d.created_at DESC, d.rowid DESC, d.id DESC"
	}
	query += " LIMIT ? OFFSET ?"
	args = append(args, limit, offset)

	rows, err := orch.DB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	resp := make([]DeploymentResponse, 0)
	for rows.Next() {
		var d db.Deployment
		var serviceName, serviceSlug, projectID, projectName, nodeID, nodeName string
		if err := rows.Scan(
			&d.ID, &d.ServiceID, &serviceName, &serviceSlug,
			&projectID, &projectName, &nodeID, &nodeName,
			&d.CommitHash, &d.CommitMessage, &d.Branch, &d.Author,
			&d.Status, &d.Url, &d.Steps, &d.DurationMs,
			&d.StartedAt, &d.FinishedAt, &d.CreatedAt,
		); err != nil {
			return nil, err
		}
		d.Steps = lastStepLogs(d.Steps)
		item := mapDeploymentToResponse(d)
		item.ServiceName = serviceName
		item.ServiceSlug = serviceSlug
		item.ProjectID = projectID
		item.ProjectName = projectName
		item.NodeID = nodeID
		item.NodeName = nodeName
		resp = append(resp, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return resp, nil
}

// storedDeployments returns the deployments of a service as they are stored, without their logs.
func storedDeployments(ctx context.Context, conn *sql.DB, serviceID string, limit, offset int) ([]db.Deployment, error) {
	rows, err := conn.QueryContext(ctx, `SELECT id, service_id, commit_hash, commit_message, branch, author, status,
		url, steps, duration_ms, started_at, finished_at, created_at FROM deployments WHERE service_id = ?
		ORDER BY created_at DESC, rowid DESC, id DESC LIMIT ? OFFSET ?`, serviceID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	deps := []db.Deployment{}
	for rows.Next() {
		var d db.Deployment
		if err := rows.Scan(&d.ID, &d.ServiceID, &d.CommitHash, &d.CommitMessage, &d.Branch, &d.Author, &d.Status,
			&d.Url, &d.Steps, &d.DurationMs, &d.StartedAt, &d.FinishedAt, &d.CreatedAt); err != nil {
			return nil, err
		}
		d.Steps = lastStepLogs(d.Steps)
		deps = append(deps, d)
	}
	return deps, rows.Err()
}

func handleCancelDeployment(orch *orchestrator.Orchestrator, depID string, expectedServiceID string, w http.ResponseWriter, r *http.Request) {
	if expectedServiceID != "" {
		existing, err := orch.GetDeployment(r.Context(), depID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				RespondError(w, http.StatusNotFound, "deployment not found")
				return
			}
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if existing.ServiceID != expectedServiceID {
			RespondError(w, http.StatusNotFound, "deployment not found for service")
			return
		}
	}

	updated, err := orch.CancelDeployment(r.Context(), depID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			RespondError(w, http.StatusNotFound, "deployment not found")
			return
		}
		if errors.Is(err, orchestrator.ErrDeploymentNotCancellable) {
			RespondError(w, http.StatusConflict, err.Error())
			return
		}
		RespondError(w, http.StatusInternalServerError, err.Error())
		return
	}
	RespondJSON(w, http.StatusOK, mapDeploymentToResponse(updated))
}

func handleCancelServiceDeployment(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		serviceID := chi.URLParam(r, "id")
		depID := chi.URLParam(r, "deploymentId")
		handleCancelDeployment(orch, depID, serviceID, w, r)
	}
}

func registerDeploymentRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Route("/deployments", func(r chi.Router) {
		// GET /api/v1/deployments?serviceId=...&status=queued,building,deploying&limit=...&offset=...
		r.Get("/", func(w http.ResponseWriter, r *http.Request) {
			serviceID := strings.TrimSpace(r.URL.Query().Get("serviceId"))
			statusParam := strings.TrimSpace(r.URL.Query().Get("status"))

			var statuses []string
			if statusParam != "" {
				for _, part := range strings.Split(statusParam, ",") {
					s := strings.TrimSpace(strings.ToLower(part))
					if s != "" {
						statuses = append(statuses, s)
					}
				}
			}

			limit, offset := deploymentPage(r)

			resp, err := queryEnrichedDeployments(r.Context(), orch, serviceID, statuses, limit, offset, false)
			if err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}
			RespondJSON(w, http.StatusOK, resp)
		})

		// GET /api/v1/deployments/queue — active queued/building/deploying across all services
		r.Get("/queue", func(w http.ResponseWriter, r *http.Request) {
			resp, err := queryEnrichedDeployments(
				r.Context(),
				orch,
				"",
				[]string{"queued", "building", "deploying"},
				100,
				0,
				true,
			)
			if err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}
			RespondJSON(w, http.StatusOK, resp)
		})

		// GET /api/v1/deployments/{id}
		r.Get("/{id}", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			dep, err := orch.GetDeployment(r.Context(), id)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					RespondError(w, http.StatusNotFound, "deployment not found")
					return
				}
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			RespondJSON(w, http.StatusOK, mapDeploymentToResponse(dep))
		})

		// POST /api/v1/deployments/{id}/cancel
		r.Post("/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			handleCancelDeployment(orch, id, "", w, r)
		})

		// POST /api/v1/deployments/{id}/rollback
		r.Post("/{id}/rollback", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			dep, err := orch.RollbackDeployment(r.Context(), id)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					RespondError(w, http.StatusNotFound, "deployment not found")
					return
				}
				if errors.Is(err, orchestrator.ErrInvalidRollbackTarget) {
					RespondError(w, http.StatusBadRequest, err.Error())
					return
				}
				RespondError(w, deployErrorStatus(err), err.Error())
				return
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"deploymentId": dep.ID,
				"status":       dep.Status,
			})
		})

		// GET /api/v1/deployments/{id}/logs (SSE)
		r.Get("/{id}/logs", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			dep, err := orch.GetDeployment(r.Context(), id)
			if err != nil {
				RespondError(w, http.StatusNotFound, "deployment not found")
				return
			}

			flusher, ok := w.(http.Flusher)
			if !ok {
				RespondError(w, http.StatusInternalServerError, "Streaming unsupported")
				return
			}

			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Connection", "keep-alive")
			w.Header().Set("X-Accel-Buffering", "no")

			// Initial logs
			if dep.Logs != "" {
				lines := strings.Split(dep.Logs, "\n")
				for _, line := range lines {
					trimmed := strings.TrimSpace(line)
					if trimmed != "" {
						chunk, _ := json.Marshal(map[string]any{
							"deployment_id": id,
							"step":          "Log",
							"message":       trimmed,
							"status":        dep.Status,
						})
						_, _ = fmt.Fprintf(w, "event: log\ndata: %s\n\n", chunk)
					}
				}
				flusher.Flush()
			}

			// If already terminal state, emit terminal event and return
			if dep.Status == "live" || dep.Status == "failed" || dep.Status == "superseded" || dep.Status == "cancelled" || dep.Status == "skipped" {
				terminalStep := "Live"
				if dep.Status == "cancelled" {
					terminalStep = "Cancelled"
				} else if dep.Status == "skipped" {
					terminalStep = "Skipped"
				}
				terminalMsg, _ := json.Marshal(map[string]any{
					"deployment_id": id,
					"status":        dep.Status,
					"step":          terminalStep,
					"done":          true,
				})
				_, _ = fmt.Fprintf(w, "event: log\ndata: %s\n\n", terminalMsg)
				flusher.Flush()
				return
			}

			sub := orch.Bus().Subscribe()
			defer orch.Bus().Unsubscribe(sub)

			ctx := r.Context()
			for {
				select {
				case <-ctx.Done():
					return
				case ev, ok := <-sub:
					if !ok {
						return
					}
					if ev.Type == events.EventDeploymentLog {
						if p, ok := ev.Payload.(map[string]any); ok && p["deployment_id"] == id {
							data, _ := json.Marshal(p)
							_, _ = fmt.Fprintf(w, "event: log\ndata: %s\n\n", data)
							flusher.Flush()

							if p["step"] == "Live" || p["status"] == "live" || p["status"] == "failed" || p["status"] == "cancelled" || p["status"] == "skipped" || p["is_error"] == true {
								return
							}
						}
					}
				}
			}
		})

		// GET /api/v1/deployments/{id}/logs/history
		r.Get("/{id}/logs/history", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			dep, err := orch.GetDeployment(r.Context(), id)
			if err != nil {
				RespondError(w, http.StatusNotFound, "deployment not found")
				return
			}

			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte(dep.Logs))
		})
	})
}

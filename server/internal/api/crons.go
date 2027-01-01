package api

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
)

// CronJobResponse represents a scheduled service cron job along with its last execution status.
type CronJobResponse struct {
	ID         string  `json:"id"`
	ServiceID  string  `json:"serviceId"`
	Name       string  `json:"name"`
	Schedule   string  `json:"schedule"`
	Command    string  `json:"command"`
	Status     string  `json:"status"`
	LastRunAt  *string `json:"lastRunAt,omitempty"`
	NextRunAt  *string `json:"nextRunAt,omitempty"`
	LastStatus *string `json:"lastStatus,omitempty"`
	CreatedAt  string  `json:"createdAt"`
}

// CronJobRunResponse models the execution telemetry (exit code, output logs, duration) of a single run.
type CronJobRunResponse struct {
	ID         string `json:"id"`
	CronJobID  string `json:"cronJobId"`
	StartedAt  string `json:"startedAt"`
	FinishedAt string `json:"finishedAt,omitempty"`
	DurationMS int64  `json:"durationMs"`
	Status     string `json:"status"`
	ExitCode   int64  `json:"exitCode"`
	Output     string `json:"output"`
}

// CreateCronJobRequest specifies properties needed to create a new cron schedule for a service.
type CreateCronJobRequest struct {
	Name     string `json:"name"`
	Schedule string `json:"schedule"`
	Command  string `json:"command"`
}

// UpdateCronJobRequest allows modifying an existing cron job schedule, command, or active status.
type UpdateCronJobRequest struct {
	Name     *string `json:"name,omitempty"`
	Schedule *string `json:"schedule,omitempty"`
	Command  *string `json:"command,omitempty"`
	Status   *string `json:"status,omitempty"`
}

// formatCronJob converts a database CronJob model and recent runs into an API response struct.
func formatCronJob(job db.CronJob, runs []db.CronJobRun) CronJobResponse {
	resp := CronJobResponse{
		ID:        job.ID,
		ServiceID: job.ServiceID,
		Name:      job.Name,
		Schedule:  job.Schedule,
		Command:   job.Command,
		Status:    job.Status,
		CreatedAt: job.CreatedAt.Format(time.RFC3339),
	}

	if len(runs) > 0 {
		latest := runs[0]
		lastRun := latest.StartedAt.Format(time.RFC3339)
		resp.LastRunAt = &lastRun
		lastStat := latest.Status
		resp.LastStatus = &lastStat
	}

	return resp
}

// formatCronJobRun converts a database run record into a structured API response.
func formatCronJobRun(r db.CronJobRun) CronJobRunResponse {
	duration := int64(0)
	finStr := ""
	if r.FinishedAt.Valid {
		finStr = r.FinishedAt.Time.Format(time.RFC3339)
		duration = r.FinishedAt.Time.Sub(r.StartedAt).Milliseconds()
		if duration < 0 {
			duration = 0
		}
	}

	return CronJobRunResponse{
		ID:         r.ID,
		CronJobID:  r.CronJobID,
		StartedAt:  r.StartedAt.Format(time.RFC3339),
		FinishedAt: finStr,
		DurationMS: duration,
		Status:     r.Status,
		ExitCode:   r.ExitCode,
		Output:     r.Output,
	}
}

func registerCronRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Route("/services/{id}/crons", func(r chi.Router) {
		// GET /api/v1/services/{id}/crons
		r.Get("/", func(w http.ResponseWriter, r *http.Request) {
			serviceID := chi.URLParam(r, "id")
			jobs, err := orch.Queries().ListCronJobsByService(r.Context(), serviceID)
			if err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			result := make([]CronJobResponse, 0, len(jobs))
			for _, job := range jobs {
				runs, _ := orch.Queries().ListCronJobRuns(r.Context(), job.ID)
				result = append(result, formatCronJob(job, runs))
			}
			RespondJSON(w, http.StatusOK, result)
		})

		// POST /api/v1/services/{id}/crons
		r.With(needsContainers(orch)).Post("/", func(w http.ResponseWriter, r *http.Request) {
			serviceID := chi.URLParam(r, "id")
			var req CreateCronJobRequest
			if err := DecodeJSON(r, &req); err != nil {
				RespondError(w, http.StatusBadRequest, "invalid request body")
				return
			}

			req.Name = strings.TrimSpace(req.Name)
			req.Schedule = strings.TrimSpace(req.Schedule)
			req.Command = strings.TrimSpace(req.Command)
			if req.Name == "" || req.Schedule == "" || req.Command == "" {
				RespondError(w, http.StatusBadRequest, "name, schedule, and command are required")
				return
			}
			if err := orchestrator.ValidateCron(req.Schedule); err != nil {
				RespondError(w, http.StatusBadRequest, "invalid cron schedule: "+err.Error())
				return
			}

			if refuseRestrictedCron(w, r, orch, serviceID) {
				return
			}

			b := make([]byte, 6)
			_, _ = rand.Read(b)
			cronID := "cron-" + hex.EncodeToString(b)

			job, err := orch.Queries().CreateCronJob(r.Context(), db.CreateCronJobParams{
				ID:        cronID,
				ServiceID: serviceID,
				Name:      req.Name,
				Schedule:  req.Schedule,
				Command:   req.Command,
				Status:    "active",
			})
			if err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			RespondJSON(w, http.StatusCreated, formatCronJob(job, nil))
		})

		// GET /api/v1/services/{id}/crons/{cronId}
		r.Get("/{cronId}", func(w http.ResponseWriter, r *http.Request) {
			job, ok := cronJobOfService(w, r, orch)
			if !ok {
				return
			}
			runs, _ := orch.Queries().ListCronJobRuns(r.Context(), job.ID)
			RespondJSON(w, http.StatusOK, formatCronJob(job, runs))
		})

		// PATCH /api/v1/services/{id}/crons/{cronId}
		r.Patch("/{cronId}", func(w http.ResponseWriter, r *http.Request) {
			job, ok := cronJobOfService(w, r, orch)
			if !ok {
				return
			}

			if refuseRestrictedCron(w, r, orch, job.ServiceID) {
				return
			}
			var req UpdateCronJobRequest
			if err := DecodeJSON(r, &req); err != nil {
				RespondError(w, http.StatusBadRequest, "invalid request body")
				return
			}

			name := job.Name
			if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
				name = strings.TrimSpace(*req.Name)
			}
			schedule := job.Schedule
			if req.Schedule != nil {
				trimmed := strings.TrimSpace(*req.Schedule)
				if err := orchestrator.ValidateCron(trimmed); err != nil {
					RespondError(w, http.StatusBadRequest, "invalid cron schedule: "+err.Error())
					return
				}
				schedule = trimmed
			}
			command := job.Command
			if req.Command != nil {
				trimmed := strings.TrimSpace(*req.Command)
				if trimmed == "" {
					RespondError(w, http.StatusBadRequest, "command cannot be empty")
					return
				}
				command = trimmed
			}
			status := job.Status
			if req.Status != nil && (*req.Status == "active" || *req.Status == "paused") {
				status = *req.Status
			}

			updated, err := orch.Queries().UpdateCronJob(r.Context(), db.UpdateCronJobParams{
				ID:       job.ID,
				Name:     name,
				Schedule: schedule,
				Command:  command,
				Status:   status,
			})
			if err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			runs, _ := orch.Queries().ListCronJobRuns(r.Context(), job.ID)
			RespondJSON(w, http.StatusOK, formatCronJob(updated, runs))
		})

		// DELETE /api/v1/services/{id}/crons/{cronId}
		r.Delete("/{cronId}", func(w http.ResponseWriter, r *http.Request) {
			job, ok := cronJobOfService(w, r, orch)
			if !ok {
				return
			}

			if refuseRestrictedCron(w, r, orch, job.ServiceID) {
				return
			}
			if err := orch.Queries().DeleteCronJob(r.Context(), job.ID); err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}
			RespondJSON(w, http.StatusOK, map[string]bool{"success": true})
		})

		// POST /api/v1/services/{id}/crons/{cronId}/run
		r.Post("/{cronId}/run", func(w http.ResponseWriter, r *http.Request) {
			job, ok := cronJobOfService(w, r, orch)
			if !ok {
				return
			}

			if refuseRestrictedCron(w, r, orch, job.ServiceID) {
				return
			}
			run, err := orch.ExecuteCronJob(r.Context(), job)
			if err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			RespondJSON(w, http.StatusOK, formatCronJobRun(*run))
		})

		// GET /api/v1/services/{id}/crons/{cronId}/runs
		r.Get("/{cronId}/runs", func(w http.ResponseWriter, r *http.Request) {
			job, ok := cronJobOfService(w, r, orch)
			if !ok {
				return
			}
			runs, err := orch.Queries().ListCronJobRuns(r.Context(), job.ID)
			if err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			result := make([]CronJobRunResponse, 0, len(runs))
			for _, run := range runs {
				result = append(result, formatCronJobRun(run))
			}
			RespondJSON(w, http.StatusOK, result)
		})
	})
}

// lastCronRun is the latest run of an active cron job, for the alerts.
type lastCronRun struct {
	target, job string
	failed      bool
	exitCode    int64
	// outdated means that the run says nothing about now: the job was changed or resumed since, or
	// the service was down on purpose at that time.
	outdated bool
}

// lastCronRuns returns the latest run of every active cron job that ran, by service.
func lastCronRuns(ctx context.Context, orch *orchestrator.Orchestrator) (map[string][]lastCronRun, error) {
	// MAX(rowid) comes from the index. Sorting by date would read every run of the job each minute.
	rows, err := orch.DB().QueryContext(ctx, `
		SELECT j.id, j.service_id, j.name, j.updated_at, r.status, r.exit_code, r.started_at,
			COALESCE((SELECT state FROM service_health WHERE service_id = j.service_id
				AND at < (unixepoch(r.started_at) + 1) * 1000 ORDER BY id DESC LIMIT 1), '')
		FROM cron_jobs j
		JOIN cron_job_runs r ON r.rowid = (SELECT MAX(rowid) FROM cron_job_runs WHERE cron_job_id = j.id)
		WHERE j.status = 'active'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]lastCronRun{}
	for rows.Next() {
		var id, serviceID, status, health string
		var changedAt, ranAt time.Time
		var run lastCronRun
		if err := rows.Scan(&id, &serviceID, &run.job, &changedAt, &status, &run.exitCode, &ranAt, &health); err != nil {
			return nil, err
		}
		run.target = serviceID + " " + id
		run.failed = status == "failed"
		run.outdated = ranAt.Before(changedAt) || health == orchestrator.HealthStopped || health == orchestrator.HealthMaintenance
		out[serviceID] = append(out[serviceID], run)
	}
	return out, rows.Err()
}

// cronJobOfService returns the cron job in the URL, or answers 404 when the service there has no such job.
func cronJobOfService(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator) (db.CronJob, bool) {
	job, err := orch.Queries().GetCronJobByID(r.Context(), chi.URLParam(r, "cronId"))
	if errors.Is(err, sql.ErrNoRows) || err == nil && job.ServiceID != chi.URLParam(r, "id") {
		RespondError(w, http.StatusNotFound, "cron job not found")
		return db.CronJob{}, false
	}
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return db.CronJob{}, false
	}
	return job, true
}

// refuseRestrictedCron refuses a member a command in the containers of a service that refuseRestricted guards.
func refuseRestrictedCron(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, serviceID string) bool {
	srv, err := orch.Queries().GetServiceByID(r.Context(), serviceID)
	if errors.Is(err, sql.ErrNoRows) {
		RespondError(w, http.StatusNotFound, "service not found")
		return true
	}
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return true
	}
	return refuseRestricted(w, r, orch, srv)
}

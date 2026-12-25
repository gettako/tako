package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
)

// CreateProjectRequest specifies the required parameters to create a new cluster project.
type CreateProjectRequest struct {
	Name        string   `json:"name"`
	Slug        string   `json:"slug"`
	Description string   `json:"description"`
	Environment string   `json:"environment"`
	Tags        []string `json:"tags"`
}

// UpdateProjectRequest allows modifying existing project metadata, tags, and environments.
type UpdateProjectRequest struct {
	Name        *string   `json:"name"`
	Slug        *string   `json:"slug"`
	Description *string   `json:"description"`
	Environment *string   `json:"environment"`
	Tags        *[]string `json:"tags"`
}

// ProjectResponse represents a cluster project enriched with total and healthy service counts.
type ProjectResponse struct {
	ID                   string   `json:"id"`
	Name                 string   `json:"name"`
	Slug                 string   `json:"slug"`
	Description          string   `json:"description"`
	Environment          string   `json:"environment"`
	Status               string   `json:"status"`
	Tags                 []string `json:"tags"`
	CreatedAt            string   `json:"createdAt"`
	UpdatedAt            string   `json:"updatedAt"`
	ServicesCount        int      `json:"servicesCount"`
	HealthyServicesCount int      `json:"healthyServicesCount"`
}

var (
	nonSlugChars = regexp.MustCompile(`[^a-z0-9]+`)
	projectSlug  = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

// invalidProjectFields applies the console's rules for a project and says what is wrong, if anything.
func invalidProjectFields(slug, environment string) string {
	if len(slug) > 63 || !projectSlug.MatchString(slug) {
		return "invalid slug: use up to 63 lowercase letters, numbers and single hyphens"
	}
	if !slices.Contains([]string{"production", "staging", "preview"}, environment) {
		return "invalid environment: use production, staging or preview"
	}
	return ""
}

// mapProjectToResponse converts a db.Project entity into an API response, computing overall project health status.
// Services that were never deployed are counted, but say nothing about its health.
func mapProjectToResponse(p db.Project, servicesCount, healthyServicesCount, notDeployed int) ProjectResponse {
	var tags []string
	if p.Tags != "" {
		_ = json.Unmarshal([]byte(p.Tags), &tags)
	}
	if tags == nil {
		tags = []string{}
	}

	status := p.Status
	if deployed := servicesCount - notDeployed; deployed > 0 {
		if healthyServicesCount == 0 {
			status = "unhealthy"
		} else if healthyServicesCount < deployed {
			status = "degraded"
		} else {
			status = "healthy"
		}
	}

	return ProjectResponse{
		ID:                   p.ID,
		Name:                 p.Name,
		Slug:                 p.Slug,
		Description:          p.Description,
		Environment:          p.Environment,
		Status:               status,
		Tags:                 tags,
		CreatedAt:            p.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		UpdatedAt:            p.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
		ServicesCount:        servicesCount,
		HealthyServicesCount: healthyServicesCount,
	}
}

func registerProjectRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Route("/projects", func(r chi.Router) {
		r.Get("/", func(w http.ResponseWriter, r *http.Request) {
			projects, err := orch.Queries().ListProjects(r.Context())
			if err != nil {
				if isSQLiteUniqueErr(err) {
					RespondError(w, http.StatusConflict, "project with this slug already exists")
					return
				}
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			// Pre-compute service counts per project and account for offline nodes
			allServices, _ := orch.Queries().ListAllServices(r.Context())
			nodes, _ := orch.Queries().ListNodes(r.Context())
			nodeOfflineMap := make(map[string]bool, len(nodes))
			for _, n := range nodes {
				if n.Status == "offline" {
					nodeOfflineMap[n.ID] = true
				}
			}

			servicesCountMap := make(map[string]int)
			healthyCountMap := make(map[string]int)
			notDeployedMap := make(map[string]int)
			for _, s := range allServices {
				servicesCountMap[s.ProjectID]++
				isHostOffline := nodeOfflineMap[s.NodeID]
				if (s.Status == "running" || s.Status == "healthy") && !isHostOffline {
					healthyCountMap[s.ProjectID]++
				}
				if s.Status == orchestrator.StatusNotDeployed {
					notDeployedMap[s.ProjectID]++
				}
			}

			items := make([]ProjectResponse, 0, len(projects))
			for _, p := range projects {
				items = append(items, mapProjectToResponse(p, servicesCountMap[p.ID], healthyCountMap[p.ID], notDeployedMap[p.ID]))
			}
			RespondJSON(w, http.StatusOK, items)
		})

		r.Post("/", func(w http.ResponseWriter, r *http.Request) {
			var req CreateProjectRequest
			if err := DecodeJSON(r, &req); err != nil {
				RespondError(w, http.StatusBadRequest, "invalid request body")
				return
			}
			if req.Name == "" {
				RespondError(w, http.StatusBadRequest, "name is required")
				return
			}
			if req.Slug == "" {
				req.Slug = strings.Trim(nonSlugChars.ReplaceAllString(strings.ToLower(req.Name), "-"), "-")
			}
			if req.Environment == "" {
				req.Environment = "production"
			}
			if msg := invalidProjectFields(req.Slug, req.Environment); msg != "" {
				RespondError(w, http.StatusBadRequest, msg)
				return
			}
			tagsJSON, _ := json.Marshal(req.Tags)

			p, err := orch.Queries().CreateProject(r.Context(), db.CreateProjectParams{
				ID:          "proj-" + randomHexID(8),
				Name:        req.Name,
				Slug:        req.Slug,
				Description: req.Description,
				Environment: req.Environment,
				Status:      "healthy",
				Tags:        string(tagsJSON),
			})
			if err != nil {
				if isSQLiteUniqueErr(err) {
					RespondError(w, http.StatusConflict, "project with this slug already exists")
					return
				}
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
				Action:     "create_project",
				TargetType: "project",
				TargetID:   p.ID,
				TargetName: p.Name,
				Metadata: map[string]interface{}{
					"environment": p.Environment,
					"slug":        p.Slug,
				},
			})

			RespondJSON(w, http.StatusCreated, mapProjectToResponse(p, 0, 0, 0))
		})

		r.Get("/{id}", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			p, err := orch.Queries().GetProjectByID(r.Context(), id)
			if err != nil && errors.Is(err, sql.ErrNoRows) {
				p, err = orch.Queries().GetProjectBySlug(r.Context(), id)
			}
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					RespondError(w, http.StatusNotFound, "project not found")
					return
				}
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			services, _ := orch.Queries().ListServicesByProject(r.Context(), p.ID)
			healthyCount, notDeployed := 0, 0
			for _, s := range services {
				node, _ := orch.Queries().GetNodeByID(r.Context(), s.NodeID)
				if (s.Status == "running" || s.Status == "healthy") && node.Status != "offline" {
					healthyCount++
				}
				if s.Status == orchestrator.StatusNotDeployed {
					notDeployed++
				}
			}

			RespondJSON(w, http.StatusOK, mapProjectToResponse(p, len(services), healthyCount, notDeployed))
		})

		updateHandler := func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			p, err := orch.Queries().GetProjectByID(r.Context(), id)
			if err != nil && errors.Is(err, sql.ErrNoRows) {
				p, err = orch.Queries().GetProjectBySlug(r.Context(), id)
			}
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					RespondError(w, http.StatusNotFound, "project not found")
					return
				}
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			var req UpdateProjectRequest
			if err := DecodeJSON(r, &req); err != nil {
				RespondError(w, http.StatusBadRequest, "invalid request body")
				return
			}

			name := p.Name
			if req.Name != nil && *req.Name != "" {
				name = *req.Name
			}

			slug := p.Slug
			if req.Slug != nil && *req.Slug != "" {
				slug = *req.Slug
			}

			desc := p.Description
			if req.Description != nil {
				desc = *req.Description
			}

			env := p.Environment
			if req.Environment != nil && *req.Environment != "" {
				env = *req.Environment
			}
			// Values stored before these rules existed stay valid until they are changed.
			checkSlug, checkEnv := slug, env
			if slug == p.Slug {
				checkSlug = "unchanged"
			}
			if env == p.Environment {
				checkEnv = "production"
			}
			if msg := invalidProjectFields(checkSlug, checkEnv); msg != "" {
				RespondError(w, http.StatusBadRequest, msg)
				return
			}

			tagsStr := p.Tags
			if req.Tags != nil {
				tagsJSON, _ := json.Marshal(*req.Tags)
				tagsStr = string(tagsJSON)
			}

			updated, err := orch.Queries().UpdateProject(r.Context(), db.UpdateProjectParams{
				ID:          p.ID,
				Name:        name,
				Slug:        slug,
				Description: desc,
				Environment: env,
				Tags:        tagsStr,
			})
			if err != nil {
				if isSQLiteUniqueErr(err) {
					RespondError(w, http.StatusConflict, "project with this slug already exists")
					return
				}
				RespondError(w, http.StatusBadRequest, err.Error())
				return
			}

			_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
				Action:     "update_project",
				TargetType: "project",
				TargetID:   updated.ID,
				TargetName: updated.Name,
				Metadata: map[string]interface{}{
					"environment": updated.Environment,
					"slug":        updated.Slug,
				},
			})

			services, _ := orch.Queries().ListServicesByProject(r.Context(), updated.ID)
			healthyCount, notDeployed := 0, 0
			for _, s := range services {
				node, _ := orch.Queries().GetNodeByID(r.Context(), s.NodeID)
				if (s.Status == "running" || s.Status == "healthy") && node.Status != "offline" {
					healthyCount++
				}
				if s.Status == orchestrator.StatusNotDeployed {
					notDeployed++
				}
			}

			RespondJSON(w, http.StatusOK, mapProjectToResponse(updated, len(services), healthyCount, notDeployed))
		}

		r.Patch("/{id}", updateHandler)
		r.Put("/{id}", updateHandler)

		r.Delete("/{id}", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			p, err := orch.Queries().GetProjectByID(r.Context(), id)
			if err != nil && errors.Is(err, sql.ErrNoRows) {
				p, err = orch.Queries().GetProjectBySlug(r.Context(), id)
			}
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					RespondError(w, http.StatusNotFound, "project not found")
					return
				}
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			// Project can only be deleted if it has no services, unless cascade=true
			services, err := orch.Queries().ListServicesByProject(r.Context(), p.ID)
			if err != nil {
				if isSQLiteUniqueErr(err) {
					RespondError(w, http.StatusConflict, "project with this slug already exists")
					return
				}
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}
			cascade := r.URL.Query().Get("cascade") == "true"
			if len(services) > 0 {
				if !cascade {
					RespondError(w, http.StatusBadRequest, "cannot delete project: project contains services. Please delete all services first.")
					return
				}
				for _, srv := range services {
					if refuseUnprotecting(w, r, orch, srv.ID, allDomains) {
						return
					}
				}
				// Cascade delete all child services
				for _, srv := range services {
					if srv.NodeID != "" && srv.Slug != "" {
						containerName := "tako-app-" + srv.Slug
						_ = orch.DispatchContainerAction(r.Context(), srv.NodeID, containerName, "remove")
					}
					_ = orch.Queries().DeleteServiceDomains(r.Context(), srv.ID)
					_ = orch.Queries().DeleteServiceEnvVars(r.Context(), srv.ID)
					if err := orch.Queries().DeleteService(r.Context(), srv.ID); err != nil {
						RespondError(w, http.StatusInternalServerError, "failed to cascade delete service: "+err.Error())
						return
					}
					_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
						Action:     "delete_service",
						TargetType: "service",
						TargetID:   srv.ID,
						TargetName: srv.Name,
					})
				}
			}

			if err := orch.Queries().DeleteProject(r.Context(), p.ID); err != nil {
				RespondError(w, http.StatusInternalServerError, err.Error())
				return
			}

			_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
				Action:     "delete_project",
				TargetType: "project",
				TargetID:   p.ID,
				TargetName: p.Name,
			})

			RespondJSON(w, http.StatusOK, map[string]bool{"success": true})
		})

		r.Get("/{id}/env", handleListProjectEnvVars(orch))
		r.With(RequireAdmin).Post("/{id}/env", handleUpdateProjectEnvVars(orch))
		r.With(RequireAdmin).Delete("/{id}/env/{key}", handleDeleteProjectEnvVar(orch))
	})
}

type ProjectEnvVarResponse struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectId"`
	Key       string `json:"key"`
	Value     string `json:"value"`
	IsSecret  bool   `json:"isSecret"`
}

func handleListProjectEnvVars(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if _, err := orch.Queries().GetProjectByID(r.Context(), id); err != nil {
			RespondError(w, http.StatusNotFound, "project not found")
			return
		}
		vars, err := orch.Queries().ListProjectEnvVars(r.Context(), id)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		res := make([]ProjectEnvVarResponse, 0, len(vars))
		for _, v := range vars {
			val := secretMask
			if v.IsSecret != 1 {
				val, _ = security.Decrypt(v.Value)
			}
			res = append(res, ProjectEnvVarResponse{
				ID:        v.ID,
				ProjectID: v.ProjectID,
				Key:       v.Key,
				Value:     val,
				IsSecret:  v.IsSecret == 1,
			})
		}
		RespondJSON(w, http.StatusOK, res)
	}
}

func handleUpdateProjectEnvVars(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		_, err := orch.Queries().GetProjectByID(r.Context(), id)
		if err != nil {
			RespondError(w, http.StatusNotFound, "project not found")
			return
		}

		var reqVars []envVarInput
		if err := DecodeJSON(r, &reqVars); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		saved, err := saveProjectEnvVars(r.Context(), orch, id, reqVars)
		if err != nil {
			respondEnvError(w, err)
			return
		}
		res := make([]ProjectEnvVarResponse, 0, len(saved))
		for _, ev := range saved {
			res = append(res, ProjectEnvVarResponse{
				ID:        ev.ID,
				ProjectID: ev.ProjectID,
				Key:       ev.Key,
				Value:     maskIfSecret(ev.Value, ev.IsSecret == 1),
				IsSecret:  ev.IsSecret == 1,
			})
		}

		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "update_project_shared_env",
			TargetType: "project",
			TargetID:   id,
			TargetName: id,
			Metadata: map[string]interface{}{
				"count": len(res),
			},
		})

		RespondJSON(w, http.StatusOK, res)
	}
}

func handleDeleteProjectEnvVar(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		key := chi.URLParam(r, "key")
		if _, err := orch.Queries().GetProjectByID(r.Context(), id); err != nil {
			RespondError(w, http.StatusNotFound, "project not found")
			return
		}
		if err := orch.Queries().DeleteProjectEnvVarByKey(r.Context(), db.DeleteProjectEnvVarByKeyParams{
			ProjectID: id,
			Key:       key,
		}); err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, map[string]bool{"success": true})
	}
}

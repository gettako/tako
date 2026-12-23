package api

import (
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"strings"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
)

// MoveServiceRequest names the project a service moves to.
type MoveServiceRequest struct {
	ProjectID string `json:"projectId"`
}

// MoveServicePreview lists how a move changes the shared variables a service
// receives on its next deploy. Only keys are returned, never values.
type MoveServicePreview struct {
	FromProjectID string `json:"fromProjectId"`
	ToProjectID   string `json:"toProjectId"`
	// Gained keys come from the target project and are not set on the service itself.
	Gained []string `json:"gained"`
	// Lost keys came from the source project and are no longer applied.
	Lost []string `json:"lost"`
	// Changed keys exist in both projects with different values.
	Changed []string `json:"changed"`
}

// sharedEnvDiff compares what the service inherits from two projects. Keys the
// service sets itself are ignored: its own value wins either way.
func sharedEnvDiff(from, to []db.ProjectEnvVar, own map[string]bool) (gained, lost, changed []string) {
	value := func(v db.ProjectEnvVar) string {
		plain, _ := security.Decrypt(v.Value)
		return plain
	}
	src := make(map[string]string, len(from))
	for _, v := range from {
		src[v.Key] = value(v)
	}
	dst := make(map[string]string, len(to))
	for _, v := range to {
		dst[v.Key] = value(v)
	}
	for k, dv := range dst {
		if own[k] {
			continue
		}
		sv, ok := src[k]
		switch {
		case !ok:
			gained = append(gained, k)
		case sv != dv:
			changed = append(changed, k)
		}
	}
	for k := range src {
		if _, ok := dst[k]; !ok && !own[k] {
			lost = append(lost, k)
		}
	}
	sort.Strings(gained)
	sort.Strings(lost)
	sort.Strings(changed)
	return
}

// resolveMove loads the service and the target project and checks that the
// move is possible. It writes the error response itself and returns ok=false.
func resolveMove(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, targetID string) (db.Service, bool) {
	id := chi.URLParam(r, "id")
	srv, err := orch.Queries().GetServiceByID(r.Context(), id)
	if err != nil {
		RespondError(w, http.StatusNotFound, "service not found")
		return db.Service{}, false
	}
	targetID = strings.TrimSpace(targetID)
	if targetID == "" {
		RespondError(w, http.StatusBadRequest, "projectId is required")
		return db.Service{}, false
	}
	if targetID == srv.ProjectID {
		RespondError(w, http.StatusBadRequest, "service is already in this project")
		return db.Service{}, false
	}
	if _, err := orch.Queries().GetProjectByID(r.Context(), targetID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			RespondError(w, http.StatusNotFound, "target project not found")
		} else {
			RespondError(w, http.StatusInternalServerError, err.Error())
		}
		return db.Service{}, false
	}
	existing, err := orch.Queries().ListServicesByProject(r.Context(), targetID)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return db.Service{}, false
	}
	for _, s := range existing {
		if s.Slug == srv.Slug {
			RespondError(w, http.StatusConflict, "the target project already has a service named "+srv.Slug)
			return db.Service{}, false
		}
	}
	return srv, true
}

func movePreview(r *http.Request, orch *orchestrator.Orchestrator, srv db.Service, targetID string) (MoveServicePreview, error) {
	from, err := orch.Queries().ListProjectEnvVars(r.Context(), srv.ProjectID)
	if err != nil {
		return MoveServicePreview{}, err
	}
	to, err := orch.Queries().ListProjectEnvVars(r.Context(), targetID)
	if err != nil {
		return MoveServicePreview{}, err
	}
	own := map[string]bool{}
	if envs, err := orch.Queries().ListServiceEnvVars(r.Context(), srv.ID); err == nil {
		for _, e := range envs {
			own[e.Key] = true
		}
	}
	gained, lost, changed := sharedEnvDiff(from, to, own)
	return MoveServicePreview{
		FromProjectID: srv.ProjectID,
		ToProjectID:   targetID,
		Gained:        nonNil(gained),
		Lost:          nonNil(lost),
		Changed:       nonNil(changed),
	}, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func handleMoveServicePreview(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, ok := resolveMove(w, r, orch, r.URL.Query().Get("projectId"))
		if !ok {
			return
		}
		p, err := movePreview(r, orch, srv, strings.TrimSpace(r.URL.Query().Get("projectId")))
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		RespondJSON(w, http.StatusOK, p)
	}
}

// handleMoveService changes only the service's project. The container, its
// routes, domains, volumes and deployment history are untouched; the shared
// variables of the new project apply from the next deploy.
func handleMoveService(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req MoveServiceRequest
		if err := DecodeJSON(r, &req); err != nil {
			RespondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		srv, ok := resolveMove(w, r, orch, req.ProjectID)
		if !ok {
			return
		}
		target := strings.TrimSpace(req.ProjectID)
		preview, err := movePreview(r, orch, srv, target)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := orch.Queries().MoveService(r.Context(), db.MoveServiceParams{ProjectID: target, ID: srv.ID}); err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "move_service",
			TargetType: "service",
			TargetID:   srv.ID,
			TargetName: srv.Name,
			Metadata: map[string]interface{}{
				"fromProjectId": srv.ProjectID,
				"toProjectId":   target,
				"gainedKeys":    preview.Gained,
				"lostKeys":      preview.Lost,
				"changedKeys":   preview.Changed,
			},
		})

		updated, err := orch.Queries().GetServiceByID(r.Context(), srv.ID)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		domainsDB, _ := orch.Queries().ListServiceDomains(r.Context(), updated.ID)
		domains := make([]string, 0, len(domainsDB))
		for _, d := range domainsDB {
			domains = append(domains, d.Domain)
		}
		res := mapServiceToResponse(updated, domains, nil)
		node, _ := orch.Queries().GetNodeByID(r.Context(), updated.NodeID)
		applyConnections(&res, orch, updated, node)
		RespondJSON(w, http.StatusOK, res)
	}
}

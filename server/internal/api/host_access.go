package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

// hasHostAccess reports a service whose containers can reach the files of its node: one with a host
// bind mount, or any Compose stack. A stack can ask for much more than mounts, and its file can sit
// in a repository that only the agent reads, so its content is no basis for a check here.
func hasHostAccess(srv db.Service) bool {
	return strings.TrimSpace(srv.ComposeFile) != "" || orchestrator.IsCompose(srv) ||
		slices.ContainsFunc(storedVolumes(srv), isBind)
}

func isBind(v orchestrator.ServiceVolume) bool { return v.Type == "bind" }

func storedVolumes(srv db.Service) []orchestrator.ServiceVolume {
	var volumes []orchestrator.ServiceVolume
	_ = json.Unmarshal([]byte(srv.Volumes), &volumes)
	return volumes
}

// refuseHostAccess answers 403 to a member and reports whether it did. Who decides what runs in a
// container with host access is root on that node.
func refuseHostAccess(w http.ResponseWriter, r *http.Request) bool {
	if isAdmin(r) {
		return false
	}
	RespondError(w, http.StatusForbidden, "only an admin can create a service with a host bind mount or a Compose stack, or change what it runs")
	return true
}

// mountsOthersVolume names a volume of srv that belongs to another service on its node, or "". The
// prefixes are those of databases and Compose stacks, whose data stays after the service is deleted.
func mountsOthersVolume(ctx context.Context, orch *orchestrator.Orchestrator, srv db.Service) (string, error) {
	named := map[string]bool{}
	for _, v := range storedVolumes(srv) {
		if isBind(v) || v.Source == "tako-data-"+srv.Slug {
			continue
		}
		if strings.HasPrefix(v.Source, "tako-data-") || strings.HasPrefix(v.Source, "tako-app-") {
			return v.Source, nil
		}
		named[v.Source] = true
	}
	if len(named) == 0 {
		return "", nil
	}
	services, err := orch.Queries().ListAllServices(ctx)
	if err != nil {
		return "", err
	}
	for _, other := range services {
		if other.ID == srv.ID || (srv.NodeID != "" && other.NodeID != srv.NodeID) {
			continue
		}
		for _, v := range storedVolumes(other) {
			if !isBind(v) && named[v.Source] {
				return v.Source, nil
			}
		}
	}
	return "", nil
}

// refuseRestricted answers a member who wants to decide what runs in srv, and reports whether it did,
// when that gives the files of the node or the data of another service.
func refuseRestricted(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, srv db.Service) bool {
	if isAdmin(r) {
		return false
	}
	if hasHostAccess(srv) {
		return refuseHostAccess(w, r)
	}
	volume, err := mountsOthersVolume(r.Context(), orch, srv)
	if err != nil {
		RespondError(w, http.StatusInternalServerError, err.Error())
		return true
	}
	if volume != "" {
		RespondError(w, http.StatusForbidden, "the volume "+volume+" belongs to another service. Only an admin can mount it, or change what runs in a service that does")
		return true
	}
	return false
}

// changed reports a field that is part of the request and differs from the stored one.
func changed(requested *string, stored string) bool {
	return requested != nil && *requested != stored
}

package api

import (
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

// changed reports a field that is part of the request and differs from the stored one.
func changed(requested *string, stored string) bool {
	return requested != nil && *requested != stored
}

package orchestrator

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
)

// ImageCheck is the outcome of the last "check for update" of an image service. Error is set
// instead of the digests when the check could not be made.
type ImageCheck struct {
	Image           string `json:"image"`
	RunningDigest   string `json:"runningDigest,omitempty"`
	LatestDigest    string `json:"latestDigest,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable"`
	Error           string `json:"error,omitempty"`
	CheckedAt       string `json:"checkedAt"`
}

// ErrNoImageCheck says why a service has no image to check.
var ErrNoImageCheck = errors.New("only services deployed from a registry image can be checked for updates")

// ErrImagePinned is returned for an image reference that names a digest.
var ErrImagePinned = errors.New("the image is pinned to a digest, so its tag cannot move")

// CheckServiceImage has the service's node compare its running image with the registry and stores
// the outcome, a failed check included. Nothing is pulled or redeployed.
func (o *Orchestrator) CheckServiceImage(ctx context.Context, srv db.Service) (ImageCheck, error) {
	if srv.Image == "" || srv.Repository != "" || strings.TrimSpace(srv.ComposeFile) != "" {
		return ImageCheck{}, ErrNoImageCheck
	}
	if strings.Contains(srv.Image, "@") {
		return ImageCheck{}, ErrImagePinned
	}

	check := ImageCheck{Image: srv.Image}
	payload, _ := json.Marshal(map[string]string{
		"serviceId": srv.ID, "image": srv.Image, "registryAuth": o.registryAuth(ctx, srv),
	})
	msg, err := o.DispatchContainerActionWithResult(ctx, srv.NodeID, "tako-app-"+srv.Slug, "image-check:"+string(payload), 30*time.Second)
	var res struct {
		RunningDigest string `json:"runningDigest"`
		LatestDigest  string `json:"latestDigest"`
		UpToDate      bool   `json:"upToDate"`
	}
	switch {
	case err != nil && strings.HasPrefix(err.Error(), "unsupported action"):
		check.Error = "the node's agent is too old for this check, update the node first"
	case err != nil:
		check.Error = err.Error()
	case json.Unmarshal([]byte(msg), &res) != nil || res.LatestDigest == "":
		check.Error = "the agent sent an unreadable answer"
	default:
		check.RunningDigest, check.LatestDigest = res.RunningDigest, res.LatestDigest
		check.UpdateAvailable = !res.UpToDate
	}
	check.CheckedAt = time.Now().UTC().Format(time.RFC3339)

	_, err = o.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO service_image_checks
			(service_id, image, running_digest, latest_digest, update_available, error, checked_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		srv.ID, check.Image, check.RunningDigest, check.LatestDigest, check.UpdateAvailable, check.Error, check.CheckedAt)
	return check, err
}

// ImageChecks returns the stored check of every service whose configured image is still the one
// that was checked.
func (o *Orchestrator) ImageChecks(ctx context.Context) map[string]ImageCheck {
	out := map[string]ImageCheck{}
	rows, err := o.db.QueryContext(ctx, `
		SELECT c.service_id, c.image, c.running_digest, c.latest_digest, c.update_available, c.error, c.checked_at
		FROM service_image_checks c JOIN services s ON s.id = c.service_id AND s.image = c.image`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var c ImageCheck
		if rows.Scan(&id, &c.Image, &c.RunningDigest, &c.LatestDigest, &c.UpdateAvailable, &c.Error, &c.CheckedAt) == nil {
			out[id] = c
		}
	}
	return out
}

func (o *Orchestrator) clearImageCheck(ctx context.Context, serviceID string) {
	_, _ = o.db.ExecContext(ctx, "DELETE FROM service_image_checks WHERE service_id = ?", serviceID)
}

// registryAuth returns the X-Registry-Auth value for a service's image: the registry it names, or
// the stored one whose host matches the image. Empty means anonymous.
func (o *Orchestrator) registryAuth(ctx context.Context, srv db.Service) string {
	var active *db.Registry
	if srv.RegistryID != "" {
		if reg, err := o.queries.GetRegistryByID(ctx, srv.RegistryID); err == nil {
			active = &reg
		}
	} else if srv.Image != "" {
		regs, _ := o.queries.ListRegistries(ctx)
		for _, r := range regs {
			host := strings.TrimPrefix(strings.TrimPrefix(r.ServerUrl, "https://"), "http://")
			host = strings.TrimSuffix(host, "/")
			if strings.HasPrefix(srv.Image, host+"/") || strings.HasPrefix(srv.Image, host+":") ||
				(strings.Contains(host, "docker.io") && (strings.HasPrefix(srv.Image, "docker.io/") || (!strings.Contains(srv.Image, "/") && !strings.Contains(srv.Image, ".")))) {
				active = &r
				break
			}
		}
	}
	if active == nil {
		return ""
	}
	password, _ := security.Decrypt(active.Password)
	server := active.ServerUrl
	if strings.Contains(server, "docker.io") {
		server = "https://index.docker.io/v1/"
	}
	raw, err := json.Marshal(map[string]string{
		"username": active.Username, "password": password, "serveraddress": server,
	})
	if err != nil {
		return ""
	}
	// Docker decodes this header with the URL-safe alphabet.
	return base64.URLEncoding.EncodeToString(raw)
}

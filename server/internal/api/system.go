package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/buildinfo"
	"gettako.dev/tako/internal/orchestrator"
)

// SystemVersionResponse describes currently running release version, upstream GitHub latest, and update availability.
type SystemVersionResponse struct {
	CurrentVersion  string `json:"currentVersion"`
	Commit          string `json:"commit"`
	Channel         string `json:"channel"`
	BuildTime       string `json:"buildTime"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	// UpdateStatus is up_to_date, available or unknown (the check could not tell).
	UpdateStatus  string `json:"updateStatus"`
	CommitsBehind int    `json:"commitsBehind,omitempty"`
	// Incoming lists the first commits of main this build lacks, oldest first; CommitsBehind may be larger.
	Incoming     []CommitSummary `json:"incoming,omitempty"`
	ReleaseURL   string          `json:"releaseUrl"`
	ReleaseNotes string          `json:"releaseNotes"`
	CheckedAt    string          `json:"checkedAt"`
}

// SystemUpdateRequest parameters specifying which components (server, console, agents) to update.
type SystemUpdateRequest struct {
	Target string `json:"target"` // "traefik"
	// Force updates even while deployments are running.
	Force bool `json:"force,omitempty"`
}

// SystemUpdateResponse reports status and components updated during 1-click upgrade.
type SystemUpdateResponse struct {
	Success           bool     `json:"success"`
	Message           string   `json:"message"`
	UpdatedComponents []string `json:"updatedComponents"`
	SnapshotID        string   `json:"snapshotId,omitempty"`
}

var (
	versionCacheMu    sync.RWMutex
	cachedVersionInfo *SystemVersionResponse
	lastVersionCheck  time.Time
)

// getCurrentVersion reads the current Tako version from environment or default fallback.
func getCurrentVersion() string {
	return buildinfo.String()
}

// fetchLatestGitHubRelease returns the newest release, pre-releases included: /releases/latest
// hides them, and every release so far is one.
func fetchLatestGitHubRelease(ctx context.Context) (string, string, string, error) {
	client := &http.Client{Timeout: 4 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubAPI+"/repos/gettako/tako/releases?per_page=1", nil)
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("User-Agent", "Tako-Platform-Updater")
	req.Header.Set("Accept", "application/vnd.github.v3+json")

	resp, err := client.Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", "", "", fmt.Errorf("github api returned status %d", resp.StatusCode)
	}

	var releases []struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Body    string `json:"body"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return "", "", "", err
	}
	if len(releases) == 0 {
		return "", "", "", nil
	}
	return releases[0].TagName, releases[0].HTMLURL, releases[0].Body, nil
}

// latestReleaseTarget is the newest release tag and the commit it points at, or "" for the
// commit when either cannot be read.
func latestReleaseTarget(ctx context.Context) (tag, commit string) {
	tag, _, _, err := fetchLatestGitHubRelease(ctx)
	if err != nil || tag == "" {
		return "", ""
	}
	return tag, commitOf(ctx, tag)
}

func truncateNotes(body string) string {
	if len(body) > 300 {
		return body[:297] + "..."
	}
	return body
}

func getOrCheckSystemVersion(ctx context.Context) SystemVersionResponse {
	versionCacheMu.RLock()
	if cachedVersionInfo != nil && time.Since(lastVersionCheck) < 10*time.Minute {
		res := *cachedVersionInfo
		versionCacheMu.RUnlock()
		return res
	}
	versionCacheMu.RUnlock()

	current := getCurrentVersion()
	latest := current
	releaseURL := "https://github.com/gettako/tako/commits/main"
	releaseNotes := ""
	status := updateUnknown
	behind := 0
	var incoming []CommitSummary

	if buildinfo.Channel == "stable" {
		releaseURL = "https://github.com/gettako/tako/releases"
		if tag, url, body, err := fetchLatestGitHubRelease(ctx); err == nil && tag != "" {
			latest, releaseURL = tag, url
			releaseNotes = truncateNotes(body)
			// The images of a release carry its commit, so equal commits mean the release is running.
			if commit := commitOf(ctx, tag); commit != "" && buildinfo.Commit != "" {
				if sameCommit(buildinfo.Commit, commit) {
					status = updateUpToDate
				} else {
					status = updateAvailable
				}
			}
		}
	} else {
		cmp := compareWithMain(ctx, buildinfo.Commit)
		status, behind, incoming = cmp.Status, cmp.CommitsBehind, cmp.Commits
		if cmp.URL != "" {
			releaseURL = cmp.URL
		}
		if cmp.LatestCommit != "" {
			latest = buildinfo.Label("nightly", cmp.LatestCommit)
		}
		switch status {
		case updateAvailable:
			releaseNotes = fmt.Sprintf("%d commit(s) on main are not in this build.", behind)
		case updateUpToDate:
			releaseNotes = "This build is up to date with main."
		default:
			releaseNotes = "Could not compare this build with main. It may not be a pushed commit, or GitHub is unreachable."
		}
	}

	res := SystemVersionResponse{
		CurrentVersion:  current,
		Commit:          buildinfo.Commit,
		Channel:         buildinfo.Channel,
		BuildTime:       buildinfo.BuildTime,
		LatestVersion:   latest,
		UpdateAvailable: status == updateAvailable,
		UpdateStatus:    status,
		CommitsBehind:   behind,
		Incoming:        incoming,
		ReleaseURL:      releaseURL,
		ReleaseNotes:    releaseNotes,
		CheckedAt:       time.Now().UTC().Format(time.RFC3339),
	}

	versionCacheMu.Lock()
	cachedVersionInfo = &res
	lastVersionCheck = time.Now()
	versionCacheMu.Unlock()

	return res
}

func registerSystemRoutes(r chi.Router, db *sql.DB, orch *orchestrator.Orchestrator) {
	r.Route("/system", func(r chi.Router) {
		r.Get("/database", systemDatabaseHandler(db))

		// GET /api/v1/system/version
		r.Get("/version", func(w http.ResponseWriter, r *http.Request) {
			info := getOrCheckSystemVersion(r.Context())
			RespondJSON(w, http.StatusOK, info)
		})

		// POST /api/v1/system/version/check
		r.Post("/version/check", func(w http.ResponseWriter, r *http.Request) {
			versionCacheMu.Lock()
			cachedVersionInfo = nil
			lastVersionCheck = time.Time{}
			versionCacheMu.Unlock()

			info := getOrCheckSystemVersion(r.Context())
			RespondJSON(w, http.StatusOK, info)
		})

		registerOTARoutes(r, orch)

		// POST /api/v1/system/update: restarts the ingress. Tako itself is updated through
		// POST /api/v1/system/ota, which checks every node and rolls back.
		r.With(RequireAdmin).Post("/update", func(w http.ResponseWriter, r *http.Request) {
			var req SystemUpdateRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Target != "traefik" {
				RespondError(w, http.StatusBadRequest, `only target "traefik" is supported here; update Tako itself with POST /api/v1/system/ota`)
				return
			}
			if refuseUpdateWhileDeploying(w, r, orch, nil, req.Force || forceRequested(r)) {
				return
			}

			_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
				Action:     "system_update",
				TargetType: "cluster",
				TargetID:   "all",
				TargetName: "Traefik ingress",
				IPAddress:  extractRequestIP(r),
				Metadata:   map[string]any{"target": req.Target},
			})

			if nodes, err := orch.Queries().ListNodes(r.Context()); err == nil {
				for _, n := range nodes {
					_ = orch.DispatchContainerAction(r.Context(), n.ID, "tako-traefik", "update-traefik")
				}
			}
			RespondJSON(w, http.StatusOK, SystemUpdateResponse{
				Success:           true,
				Message:           "Traefik update initiated on every node.",
				UpdatedComponents: []string{"traefik"},
			})
		})
	})
}

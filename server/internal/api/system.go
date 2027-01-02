package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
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
	// Nodes says for each node whether its agent accepted the update.
	Nodes []NodeUpdateResult `json:"nodes"`
}

// NodeUpdateResult is one node's answer to an update request.
type NodeUpdateResult struct {
	NodeID   string `json:"nodeId"`
	NodeName string `json:"nodeName"`
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
}

var (
	versionCacheMu    sync.RWMutex
	cachedVersionInfo *SystemVersionResponse
	lastVersionCheck  time.Time
)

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

// fetchReleaseCommits returns the version tag of each tagged commit, or nothing when GitHub cannot
// say. A release has the same commit as its last release candidate, and its own tag wins.
func fetchReleaseCommits(ctx context.Context) map[string]string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubAPI+"/repos/gettako/tako/tags?per_page=100", nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Tako-Platform-Updater")
	resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var tags []struct {
		Name   string `json:"name"`
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&tags) != nil {
		return nil
	}
	out := make(map[string]string, len(tags))
	for _, t := range tags {
		if _, seen := out[t.Commit.SHA]; !seen || !strings.Contains(t.Name, "-") {
			out[t.Commit.SHA] = t.Name
		}
	}
	return out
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

	if buildinfo.Channel == "stable" {
		if releases := fetchReleaseCommits(ctx); len(releases) > 0 {
			buildinfo.SetReleases(releases)
		}
	}
	current := buildinfo.String()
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
		r.With(RequireAdmin).Get("/ca-rotation", handleCARotation(orch, ""))
		r.With(RequireAdmin).Post("/ca-rotation", handleCARotation(orch, "start"))
		r.With(RequireAdmin).Post("/ca-rotation/finalize", handleCARotation(orch, "finalize"))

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

			nodes, err := orch.Queries().ListNodes(r.Context())
			if err != nil {
				RespondError(w, http.StatusInternalServerError, "could not list the nodes: "+err.Error())
				return
			}
			results := make([]NodeUpdateResult, len(nodes))
			var wg sync.WaitGroup
			for i, n := range nodes {
				wg.Go(func() {
					results[i] = NodeUpdateResult{NodeID: n.ID, NodeName: n.Name, OK: true}
					if err := orch.DispatchContainerAction(r.Context(), n.ID, "tako-traefik", "update-traefik"); err != nil {
						results[i].OK, results[i].Error = false, err.Error()
					}
				})
			}
			wg.Wait()

			var failed []string
			for _, res := range results {
				if !res.OK {
					failed = append(failed, res.NodeName+" ("+res.Error+")")
				}
			}
			metadata := map[string]any{"target": req.Target}
			if len(failed) > 0 {
				metadata["error"] = strings.Join(failed, ", ")
			}
			_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
				Action:     "system_update",
				TargetType: "cluster",
				TargetID:   "all",
				TargetName: "Traefik ingress",
				IPAddress:  extractRequestIP(r),
				Metadata:   metadata,
			})

			if len(failed) == len(results) {
				message := "There is no node to update."
				if len(failed) > 0 {
					message = "No node accepted the Traefik update: " + strings.Join(failed, ", ")
				}
				RespondJSON(w, http.StatusBadGateway, map[string]any{
					"error": message, "status": http.StatusBadGateway, "nodes": results,
				})
				return
			}
			message := "Traefik update started on every node."
			if len(failed) > 0 {
				message = fmt.Sprintf("Traefik update started on %d of %d nodes. Failed: %s.", len(results)-len(failed), len(results), strings.Join(failed, ", "))
			}
			RespondJSON(w, http.StatusOK, SystemUpdateResponse{
				Success:           len(failed) == 0,
				Message:           message,
				UpdatedComponents: []string{"traefik"},
				Nodes:             results,
			})
		})
	})
}

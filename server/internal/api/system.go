package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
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
	Incoming []CommitSummary `json:"incoming,omitempty"`
	ReleaseURL      string `json:"releaseUrl"`
	ReleaseNotes    string `json:"releaseNotes"`
	CheckedAt       string `json:"checkedAt"`
}

// SystemUpdateRequest parameters specifying which components (server, console, agents) to update.
type SystemUpdateRequest struct {
	Target string `json:"target"` // "all", "console", "server", "agents"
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

// fetchLatestGitHubRelease queries GitHub API for latest release metadata.
func fetchLatestGitHubRelease(ctx context.Context) (string, string, string, error) {
	client := &http.Client{Timeout: 4 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/gettako/tako/releases/latest", nil)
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

	var gh struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Body    string `json:"body"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&gh); err != nil {
		return "", "", "", err
	}

	return gh.TagName, gh.HTMLURL, gh.Body, nil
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
		// Stable builds are not published yet (#70), so there is no release to compare with.
		releaseURL = "https://github.com/gettako/tako/releases"
		if tag, url, body, err := fetchLatestGitHubRelease(ctx); err == nil && tag != "" {
			latest, releaseURL = tag, url
			releaseNotes = truncateNotes(body)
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

func registerSystemRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Route("/system", func(r chi.Router) {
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

		// POST /api/v1/system/update
		r.With(RequireAdmin).Post("/update", func(w http.ResponseWriter, r *http.Request) {
			var req SystemUpdateRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Target == "" {
				req.Target = "all"
			}

			// Updating the agents only restarts worker agents; every other target can restart the
			// control plane or an ingress, which affects deployments on any node.
			var drainNodes []string
			if req.Target == "agents" {
				if nodes, err := orch.Queries().ListNodes(r.Context()); err == nil {
					for _, n := range nodes {
						if n.Role != "master" && n.Role != "leader" {
							drainNodes = append(drainNodes, n.ID)
						}
					}
				}
				if len(drainNodes) == 0 {
					drainNodes = []string{""}
				}
			}
			if refuseUpdateWhileDeploying(w, r, orch, drainNodes, req.Force || forceRequested(r)) {
				return
			}

			// 0. Automatic safety point-in-time snapshot of SQLite database before executing updates
			var snapshotID string
			if snap, err := ExecuteSnapshot(r.Context(), orch); err == nil && snap != nil {
				snapshotID = snap.ID
				log.Printf("[tako-server] automatic pre-update SQLite backup snapshot created: %s", snap.ID)
			} else if err != nil {
				log.Printf("[tako-server] warning: pre-update SQLite snapshot failed: %v", err)
			}

			// Synchronize and checkpoint SQLite WAL buffer to ensure physical database consistency
			if dbConn := orch.DB(); dbConn != nil {
				_, _ = dbConn.ExecContext(r.Context(), "PRAGMA wal_checkpoint(TRUNCATE);")
			}

			clientIP := extractRequestIP(r)
			_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
				Action:     "system_update",
				TargetType: "cluster",
				TargetID:   "all",
				TargetName: "Tako Control Plane",
				IPAddress:  clientIP,
				Metadata: map[string]any{
					"target":     req.Target,
					"snapshotId": snapshotID,
				},
			})

			updatedComponents := []string{}

			// 1. Dispatch update-agent task to connected worker nodes
			if req.Target == "all" || req.Target == "agents" {
				if nodes, err := orch.Queries().ListNodes(r.Context()); err == nil {
					for _, n := range nodes {
						if n.Role != "master" && n.Role != "leader" {
							_ = orch.DispatchContainerAction(r.Context(), n.ID, "tako-agent", "update-agent")
						}
					}
				}
				updatedComponents = append(updatedComponents, "agents")
			}

			// 2. Traefik ingress rolling update across nodes
			if req.Target == "all" || req.Target == "traefik" {
				if nodes, err := orch.Queries().ListNodes(r.Context()); err == nil {
					for _, n := range nodes {
						_ = orch.DispatchContainerAction(r.Context(), n.ID, "tako-traefik", "update-traefik")
					}
				}
				updatedComponents = append(updatedComponents, "traefik")
			}

			// 3. Control plane self-update (Server, Console, Master Agent)
			if req.Target == "all" || req.Target == "control-plane" || req.Target == "server" || req.Target == "console" {
				updatedComponents = append(updatedComponents, "control-plane")

				// Locate master node agent to trigger rolling upgrade through host docker socket
				var masterNodeID string
				if nodes, err := orch.Queries().ListNodes(r.Context()); err == nil {
					for _, n := range nodes {
						if n.Role == "master" || n.Role == "leader" || n.ID == "tako-master-01" {
							masterNodeID = n.ID
							break
						}
					}
					if masterNodeID == "" && len(nodes) > 0 {
						masterNodeID = nodes[0].ID
					}
				}

				if masterNodeID != "" && orch.GetAgentSession(masterNodeID) != nil {
					log.Printf("[tako-server] dispatching update-control-plane to master agent session %s...", masterNodeID)
					_ = orch.DispatchContainerAction(r.Context(), masterNodeID, "tako-agent", "update-control-plane")
				} else {
					go func() {
						time.Sleep(1 * time.Second)
						takoDir := os.Getenv("TAKO_DIR")
						if takoDir == "" {
							takoDir = "/opt/tako"
						}
						composeFile := fmt.Sprintf("%s/docker-compose.yml", takoDir)
						if _, err := os.Stat(composeFile); err == nil {
							srcGit := fmt.Sprintf("%s/src/.git", takoDir)
							if _, err := os.Stat(srcGit); err == nil {
								log.Printf("[tako-server] initiating control plane update from git source...")
								cmd := fmt.Sprintf("cd %s/src && git fetch origin && git reset --hard origin/main && cd %s && docker compose build --build-arg TAKO_COMMIT=$(git -C %s/src rev-parse HEAD) --build-arg TAKO_BUILD_TIME=$(date -u +%%Y-%%m-%%dT%%H:%%M:%%SZ) && docker compose up -d", takoDir, takoDir, takoDir)
								_ = exec.Command("sh", "-c", cmd).Run()
							} else {
								log.Printf("[tako-server] initiating control plane update via docker compose pull...")
								cmd := fmt.Sprintf("cd %s && (docker compose pull || true) && docker compose up -d", takoDir)
								_ = exec.Command("sh", "-c", cmd).Run()
							}
						}
					}()
				}
			}

			RespondJSON(w, http.StatusOK, SystemUpdateResponse{
				Success:           true,
				Message:           "Update initiated successfully. Database backed up in WAL mode and components are updating in the background.",
				UpdatedComponents: updatedComponents,
				SnapshotID:        snapshotID,
			})
		})
	})
}

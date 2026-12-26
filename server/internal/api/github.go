package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	gh "gettako.dev/tako/internal/github"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
)

type GitHubAppManifest = gh.Manifest
type HookAttributes = gh.HookAttributes
type ConvertManifestRequest = gh.ConvertManifestRequest
type GitHubAppOwner = gh.Owner
type GitHubInstallation = gh.Installation
type GitHubAppConfig = gh.AppConfig
type GitHubAppPublicResponse = gh.AppPublicResponse

// SyncInstallationRequest specifies an installation ID to sync repositories for.
type SyncInstallationRequest struct {
	InstallationID int64 `json:"installationId"`
}

func registerPublicGitHubRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	// Webhook receiver for GitHub App events
	r.Post("/webhooks/github", func(w http.ResponseWriter, r *http.Request) {
		handleGitHubWebhook(w, r, orch)
	})
}

func registerGitHubRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Route("/github", func(r chi.Router) {
		// GET /api/v1/github/manifest - generates GitHub App manifest
		r.Get("/manifest", func(w http.ResponseWriter, r *http.Request) {
			baseURL := r.URL.Query().Get("baseUrl")
			if baseURL == "" {
				scheme := "http"
				if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
					scheme = "https"
				}
				baseURL = fmt.Sprintf("%s://%s", scheme, r.Host)
			}
			baseURL = strings.TrimRight(baseURL, "/")

			appSlug := r.URL.Query().Get("appSlug")
			appName := r.URL.Query().Get("appName")
			if appName == "" {
				appName = fmt.Sprintf("tako-%05d", time.Now().UnixNano()%90000+10000)
			}
			if appSlug == "" {
				appSlug = appName
			}

			manifestName := strings.ToLower(strings.TrimSpace(appName))
			if manifestName == "" {
				manifestName = fmt.Sprintf("tako-%05d", time.Now().UnixNano()%90000+10000)
			}

			// Webhook URL: baseUrl is the console origin. The console proxies /api/v1/* to the
			// server, and the server receives webhooks at /api/v1/webhooks/github; there is no
			// /api/webhooks/github route, so a URL without v1 404s and no event ever arrives.
			webhookURL := baseURL + githubWebhookPath
			if strings.Contains(baseURL, "localhost") || strings.Contains(baseURL, "127.0.0.1") {
				if ds, err := orch.Queries().GetSetting(r.Context(), "domain_settings"); err == nil && ds.Value != "" {
					var domCfg struct {
						Domain string `json:"domain"`
					}
					if json.Unmarshal([]byte(ds.Value), &domCfg) == nil && domCfg.Domain != "" && !strings.Contains(domCfg.Domain, "localhost") {
						webhookURL = "https://" + strings.TrimRight(domCfg.Domain, "/") + githubWebhookPath
					}
				}
			}

			manifest := GitHubAppManifest{
				Name:        manifestName,
				Description: fmt.Sprintf("%s Cloud Infrastructure & Automated Deployments", appName),
				URL:         baseURL,
				HookAttributes: HookAttributes{
					URL:    webhookURL,
					Active: true,
				},
				RedirectURL: baseURL + "/settings?tab=git&setup=github",
				CallbackURLs: []string{
					baseURL + "/api/auth/callback/github",
				},
				// No query: GitHub adds installation_id and setup_action itself, and an address that
				// already had a setup_action ended on an error page of GitHub (#399).
				SetupURL: baseURL + "/settings",
				// GitHub only returns to the setup URL after the first install unless this is set;
				// configuring an app that is already installed would otherwise land on a GitHub 404.
				SetupOnUpdate: true,
				Public:        true,
				DefaultPermissions: map[string]string{
					"contents":      "read",
					"metadata":      "read",
					"pull_requests": "read",
					"statuses":      "write",
					"deployments":   "write",
				},
				DefaultEvents: []string{
					"push",
					"pull_request",
				},
			}

			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(manifest)
		})

		// POST /api/v1/github/manifest/convert - exchange code for App secrets
		r.With(RequireAdmin).Post("/manifest/convert", func(w http.ResponseWriter, r *http.Request) {
			var req ConvertManifestRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Code == "" {
				http.Error(w, "invalid request: code is required", http.StatusBadRequest)
				return
			}

			config, err := exchangeManifestCode(r.Context(), orch, req.Code)
			if err != nil {
				http.Error(w, fmt.Sprintf("manifest conversion failed: %v", err), http.StatusBadRequest)
				return
			}

			// The manifest above always asks for it.
			config.SetupOnUpdate = true

			// Store in cluster_settings
			cfgJSON, _ := config.MarshalSealed()
			_, _ = orch.Queries().SetSetting(r.Context(), db.SetSettingParams{
				Key:   "github_app_config",
				Value: string(cfgJSON),
			})

			// Add or update GitHub provider in git_providers
			updateGitProvidersWithApp(r.Context(), orch, config)

			// Sync any initial installation repositories
			_, _ = syncGitHubInstallationRepos(r.Context(), orch, config)

			// Record audit log
			_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
				Action:     "connect_github_app",
				TargetType: "github_app",
				TargetID:   fmt.Sprintf("%d", config.AppID),
				TargetName: config.Name,
			})

			pub := toPublicResponse(config)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(pub)
		})

		// GET /api/v1/github/app - get currently configured GitHub App
		r.Get("/app", func(w http.ResponseWriter, r *http.Request) {
			setting, err := orch.Queries().GetSetting(r.Context(), "github_app_config")
			if err != nil || setting.Value == "" {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"connected": false})
				return
			}

			var config GitHubAppConfig
			if err := json.Unmarshal([]byte(setting.Value), &config); err != nil || !config.Connected {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"connected": false})
				return
			}
			decryptGitHubAppConfig(&config)

			// Refresh git_providers to include all multi-org installations
			updateGitProvidersWithApp(r.Context(), orch, &config)

			pub := toPublicResponse(&config)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(pub)
		})

		// DELETE /api/v1/github/app - disconnect GitHub App
		r.With(RequireAdmin).Delete("/app", func(w http.ResponseWriter, r *http.Request) {
			_, _ = orch.Queries().SetSetting(r.Context(), db.SetSettingParams{
				Key:   "github_app_config",
				Value: "{}",
			})

			// Remove GitHub App from git_providers
			removeGitProvider(r.Context(), orch, "git-github-app")

			// Clear synced repositories
			_, _ = orch.Queries().SetSetting(r.Context(), db.SetSettingParams{
				Key:   "synced_repos",
				Value: "[]",
			})

			_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
				Action:     "disconnect_github_app",
				TargetType: "github_app",
				TargetID:   "github_app",
				TargetName: "GitHub App",
			})

			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "message": "GitHub App disconnected"})
		})

		// POST /api/v1/github/installations/sync - sync installation repositories
		r.Post("/installations/sync", func(w http.ResponseWriter, r *http.Request) {
			var req SyncInstallationRequest
			_ = json.NewDecoder(r.Body).Decode(&req)

			// Load current config
			setting, err := orch.Queries().GetSetting(r.Context(), "github_app_config")
			if err != nil || setting.Value == "" {
				http.Error(w, "no github app configured", http.StatusBadRequest)
				return
			}

			var config GitHubAppConfig
			if err := json.Unmarshal([]byte(setting.Value), &config); err != nil || !config.Connected {
				http.Error(w, "github app not connected", http.StatusBadRequest)
				return
			}
			decryptGitHubAppConfig(&config)

			if req.InstallationID > 0 {
				config.InstallationID = &req.InstallationID
				config.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
				cfgJSON, _ := config.MarshalSealed()
				_, _ = orch.Queries().SetSetting(r.Context(), db.SetSettingParams{
					Key:   "github_app_config",
					Value: string(cfgJSON),
				})
			}

			// Perform real synchronization from GitHub
			synced, err := syncGitHubInstallationRepos(r.Context(), orch, &config)
			if err != nil {
				// What was synced before stays stored; an old list must not look like a fresh sync.
				RespondError(w, http.StatusBadGateway, "GitHub sync failed: "+err.Error())
				return
			}

			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(synced)
		})
	})
}

func exchangeManifestCode(ctx context.Context, orch *orchestrator.Orchestrator, code string) (*GitHubAppConfig, error) {
	return gh.ExchangeManifestCode(ctx, code)
}

const githubWebhookPath = "/api/v1/webhooks/github"

// repairGitHubWebhookURL fixes an app whose webhook still points at /api/webhooks/github, the
// path older manifests registered and the console never served. Only that known-bad path is
// rewritten; a URL the owner set to anything else is left alone. Best effort: a failure is logged.
func repairGitHubWebhookURL(ctx context.Context, client *http.Client, jwt string) {
	call := func(method string, body io.Reader) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, gh.APIBaseURL+"/app/hook/config", body)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+jwt)
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		return client.Do(req)
	}
	resp, err := call(http.MethodGet, nil)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var cfg struct {
		URL string `json:"url"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&cfg) != nil {
		return
	}
	const bad = "/api/webhooks/github"
	if !strings.HasSuffix(cfg.URL, bad) {
		return
	}
	fixed := strings.TrimSuffix(cfg.URL, bad) + githubWebhookPath
	payload, _ := json.Marshal(map[string]string{"url": fixed})
	patch, err := call(http.MethodPatch, bytes.NewReader(payload))
	if err != nil {
		log.Printf("[github] could not repair the app webhook URL: %v", err)
		return
	}
	defer patch.Body.Close()
	if patch.StatusCode != http.StatusOK {
		log.Printf("[github] could not repair the app webhook URL: status %d", patch.StatusCode)
		return
	}
	log.Printf("[github] repaired the app webhook URL: %s -> %s", cfg.URL, fixed)
}

func createGitHubAppJWT(appID int64, privateKeyPEM string) (string, error) {
	return gh.CreateAppJWT(appID, privateKeyPEM)
}

const githubPageSize = 100

// githubGet reads one GitHub API resource into out. Anything but 200 is an error.
func githubGet(ctx context.Context, client *http.Client, path, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, gh.APIBaseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub returned %s", resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// githubRepoKey returns "owner/repo" in lower case for any way a GitHub repository is written, or
// "" when it is not one.
func githubRepoKey(repo string) string {
	key := strings.ToLower(strings.TrimSpace(repo))
	if _, rest, ok := strings.Cut(key, "://"); ok {
		key = rest
	}
	if i := strings.LastIndex(key, "@"); i >= 0 {
		key = key[i+1:]
	}
	key = strings.TrimPrefix(key, "www.")
	key = strings.TrimPrefix(strings.Replace(key, "github.com:", "github.com/", 1), "github.com/")
	key = strings.TrimSuffix(strings.Trim(key, "/"), ".git")
	if owner, name, ok := strings.Cut(key, "/"); !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return ""
	}
	return key
}

// reposWithoutAutoDeploy returns the synced repositories whose auto deploy an operator turned off.
func reposWithoutAutoDeploy(ctx context.Context, orch *orchestrator.Orchestrator) map[string]bool {
	off := map[string]bool{}
	setting, err := orch.Queries().GetSetting(ctx, "synced_repos")
	if err != nil {
		return off
	}
	var repos []struct {
		FullName   string `json:"fullName"`
		AutoDeploy *bool  `json:"autoDeploy"`
	}
	_ = json.Unmarshal([]byte(setting.Value), &repos)
	for _, repo := range repos {
		if repo.AutoDeploy != nil && !*repo.AutoDeploy {
			off[githubRepoKey(repo.FullName)] = true
		}
	}
	return off
}

func syncGitHubInstallationRepos(ctx context.Context, orch *orchestrator.Orchestrator, config *GitHubAppConfig) ([]map[string]any, error) {
	if config == nil || config.AppID == 0 {
		return []map[string]any{}, fmt.Errorf("github app not configured")
	}

	jwt, err := createGitHubAppJWT(config.AppID, config.PrivateKey)
	if err != nil {
		return []map[string]any{}, fmt.Errorf("failed to create GitHub App JWT: %w", err)
	}

	client := &http.Client{Timeout: 15 * time.Second}
	repairGitHubWebhookURL(ctx, client, jwt)

	// Fetch all installations for this GitHub App across all accounts & organizations
	type installation struct {
		ID      int64 `json:"id"`
		Account struct {
			Login     string `json:"login"`
			AvatarURL string `json:"avatar_url"`
			Type      string `json:"type"`
			HTMLURL   string `json:"html_url"`
		} `json:"account"`
		RepositorySelection string `json:"repository_selection"`
		CreatedAt           string `json:"created_at"`
		SuspendedAt         string `json:"suspended_at"`
	}
	var ghInstallations []installation
	for page := 1; ; page++ {
		var batch []installation
		if err := githubGet(ctx, client, fmt.Sprintf("/app/installations?per_page=%d&page=%d", githubPageSize, page), jwt, &batch); err != nil {
			return nil, fmt.Errorf("list app installations: %w", err)
		}
		ghInstallations = append(ghInstallations, batch...)
		if len(batch) < githubPageSize {
			break
		}
	}

	// If no installations found at all
	if len(ghInstallations) == 0 {
		emptyRepos := []map[string]any{}
		b, _ := json.Marshal(emptyRepos)
		_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{
			Key:   "synced_repos",
			Value: string(b),
		})
		config.InstallationID = nil
		config.Installations = []GitHubInstallation{}
		config.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		cfgJSON, _ := config.MarshalSealed()
		_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{
			Key:   "github_app_config",
			Value: string(cfgJSON),
		})
		return emptyRepos, nil
	}

	autoDeployOff := reposWithoutAutoDeploy(ctx, orch)
	var allSynced []map[string]any
	var installationsList []GitHubInstallation
	seenRepos := make(map[string]bool)

	for _, inst := range ghInstallations {
		installationsList = append(installationsList, GitHubInstallation{
			ID: inst.ID,
			Account: GitHubAppOwner{
				Login:     inst.Account.Login,
				AvatarURL: inst.Account.AvatarURL,
				Type:      inst.Account.Type,
				HTMLURL:   inst.Account.HTMLURL,
			},
			RepositorySelection: inst.RepositorySelection,
			InstalledAt:         inst.CreatedAt,
		})

		if inst.SuspendedAt != "" {
			continue // GitHub gives a suspended installation no token
		}

		token, err := gh.InstallationToken(ctx, config.AppID, config.PrivateKey, inst.ID)
		if err != nil {
			return nil, fmt.Errorf("open installation of %s: %w", inst.Account.Login, err)
		}
		for page := 1; ; page++ {
			var ghRepos struct {
				Repositories []struct {
					ID            int64  `json:"id"`
					Name          string `json:"name"`
					FullName      string `json:"full_name"`
					Private       bool   `json:"private"`
					HTMLURL       string `json:"html_url"`
					DefaultBranch string `json:"default_branch"`
					UpdatedAt     string `json:"updated_at"`
				} `json:"repositories"`
			}
			if err := githubGet(ctx, client, fmt.Sprintf("/installation/repositories?per_page=%d&page=%d", githubPageSize, page), token, &ghRepos); err != nil {
				return nil, fmt.Errorf("list repositories of %s: %w", inst.Account.Login, err)
			}
			for _, r := range ghRepos.Repositories {
				if seenRepos[r.FullName] {
					continue
				}
				seenRepos[r.FullName] = true
				allSynced = append(allSynced, map[string]any{
					"id":             fmt.Sprintf("repo-%d", r.ID),
					"providerId":     fmt.Sprintf("git-gh-%s", strings.ToLower(inst.Account.Login)),
					"installationId": inst.ID,
					"account":        inst.Account.Login,
					"accountType":    inst.Account.Type,
					"name":           r.Name,
					"fullName":       r.FullName,
					"defaultBranch":  r.DefaultBranch,
					"private":        r.Private,
					"isPrivate":      r.Private,
					"htmlUrl":        r.HTMLURL,
					"updatedAt":      r.UpdatedAt,
					"autoDeploy":     !autoDeployOff[githubRepoKey(r.FullName)],
				})
			}
			if len(ghRepos.Repositories) < githubPageSize {
				break
			}
		}
	}

	if allSynced == nil {
		allSynced = []map[string]any{}
	}

	// Update config with all installations
	config.Installations = installationsList
	if len(installationsList) > 0 {
		config.InstallationID = &installationsList[0].ID
	}
	config.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	// Save real repos to cluster_settings in database
	b, _ := json.Marshal(allSynced)
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{
		Key:   "synced_repos",
		Value: string(b),
	})

	cfgJSON, _ := config.MarshalSealed()
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{
		Key:   "github_app_config",
		Value: string(cfgJSON),
	})

	// Also update provider list
	updateGitProvidersWithApp(ctx, orch, config)

	return allSynced, nil
}

// removeGitHubInstallation forgets one installation and its repositories. The others keep theirs, and
// with them their private clones and the auto deploys that were turned off.
func removeGitHubInstallation(ctx context.Context, orch *orchestrator.Orchestrator, config *GitHubAppConfig, id int64) {
	var repos []map[string]any
	if setting, err := orch.Queries().GetSetting(ctx, "synced_repos"); err == nil {
		_ = json.Unmarshal([]byte(setting.Value), &repos)
	}
	repos = slices.DeleteFunc(repos, func(repo map[string]any) bool {
		of, _ := repo["installationId"].(float64)
		return int64(of) == id
	})
	if repos == nil {
		repos = []map[string]any{}
	}
	b, _ := json.Marshal(repos)
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{Key: "synced_repos", Value: string(b)})

	config.Installations = slices.DeleteFunc(config.Installations, func(inst GitHubInstallation) bool { return inst.ID == id })
	config.InstallationID = nil
	if len(config.Installations) > 0 {
		config.InstallationID = &config.Installations[0].ID
	}
	config.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	cfgJSON, _ := config.MarshalSealed()
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{Key: "github_app_config", Value: string(cfgJSON)})
	updateGitProvidersWithApp(ctx, orch, config)
}

func toPublicResponse(c *GitHubAppConfig) GitHubAppPublicResponse {
	return gh.ToPublicResponse(c)
}

func updateGitProvidersWithApp(ctx context.Context, orch *orchestrator.Orchestrator, config *GitHubAppConfig) {
	setting, _ := orch.Queries().GetSetting(ctx, "git_providers")
	var providers []map[string]any
	if setting.Value != "" {
		_ = json.Unmarshal([]byte(setting.Value), &providers)
	}

	// Filter out existing github-app providers so we can re-populate with fresh installations
	var filtered []map[string]any
	for _, p := range providers {
		pID, _ := p["id"].(string)
		authMethod, _ := p["authMethod"].(string)
		if authMethod != "github_app" && !strings.HasPrefix(pID, "git-gh-") && pID != "git-github-app" {
			filtered = append(filtered, p)
		}
	}

	if len(config.Installations) > 0 {
		seenLogins := make(map[string]bool)
		for _, inst := range config.Installations {
			loginKey := strings.ToLower(strings.TrimSpace(inst.Account.Login))
			if loginKey == "" || seenLogins[loginKey] {
				continue
			}
			seenLogins[loginKey] = true
			accountType := inst.Account.Type
			if accountType == "" {
				accountType = "User"
			}
			filtered = append(filtered, map[string]any{
				"id":             fmt.Sprintf("git-gh-%s", loginKey),
				"type":           "github",
				"name":           fmt.Sprintf("GitHub (%s)", inst.Account.Login),
				"username":       inst.Account.Login,
				"connected":      true,
				"avatarUrl":      inst.Account.AvatarURL,
				"connectedAt":    inst.InstalledAt,
				"authMethod":     "github_app",
				"appId":          config.AppID,
				"appSlug":        config.Slug,
				"installUrl":     config.InstallURL,
				"appSettingsUrl": config.SettingsURL(),
				"setupOnUpdate":  config.SetupOnUpdate,
				"installationId": inst.ID,
				"accountType":    accountType,
			})
		}
	} else if config.Owner.Login != "" {
		filtered = append(filtered, map[string]any{
			"id":             fmt.Sprintf("git-gh-%s", strings.ToLower(config.Owner.Login)),
			"type":           "github",
			"name":           fmt.Sprintf("GitHub (%s)", config.Owner.Login),
			"username":       config.Owner.Login,
			"connected":      true,
			"avatarUrl":      config.Owner.AvatarURL,
			"connectedAt":    config.CreatedAt,
			"authMethod":     "github_app",
			"appId":          config.AppID,
			"appSlug":        config.Slug,
			"installUrl":     config.InstallURL,
			"appSettingsUrl": config.SettingsURL(),
			"setupOnUpdate":  config.SetupOnUpdate,
		})
	}

	b, _ := json.Marshal(filtered)
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{
		Key:   "git_providers",
		Value: string(b),
	})
}

func removeGitProvider(ctx context.Context, orch *orchestrator.Orchestrator, id string) {
	setting, _ := orch.Queries().GetSetting(ctx, "git_providers")
	if setting.Value == "" {
		return
	}
	var providers []map[string]any
	_ = json.Unmarshal([]byte(setting.Value), &providers)
	var filtered []map[string]any
	for _, p := range providers {
		pID, _ := p["id"].(string)
		authMethod, _ := p["authMethod"].(string)
		if pID != id && authMethod != "github_app" && !strings.HasPrefix(pID, "git-gh-") {
			filtered = append(filtered, p)
		}
	}
	b, _ := json.Marshal(filtered)
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{
		Key:   "git_providers",
		Value: string(b),
	})
}

// refuseWebhookSync fails the delivery, so GitHub lists it as failed and it can be sent again.
func refuseWebhookSync(w http.ResponseWriter, err error) {
	log.Printf("[github] sync after an installation event failed: %v", err)
	RespondError(w, http.StatusBadGateway, "GitHub sync failed: "+err.Error())
}

func handleGitHubWebhook(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator) {
	event := r.Header.Get("X-GitHub-Event")
	if event == "" {
		event = "ping"
	}

	sig := r.Header.Get("X-Hub-Signature-256")
	if sig == "" {
		http.Error(w, "invalid or missing signature", http.StatusUnauthorized)
		return
	}
	body, err := io.ReadAll(r.Body)
	if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
		http.Error(w, "the payload is too large", http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil {
		http.Error(w, "cannot read body", http.StatusBadRequest)
		return
	}

	webhookSecret := ""
	setting, _ := orch.Queries().GetSetting(r.Context(), "github_app_config")
	if setting.Value != "" {
		var cfg GitHubAppConfig
		if err := json.Unmarshal([]byte(setting.Value), &cfg); err == nil {
			decryptGitHubAppConfig(&cfg)
			webhookSecret = cfg.WebhookSecret
		}
	}
	if webhookSecret == "" {
		if s, err := orch.Queries().GetSetting(r.Context(), "github_webhook_secret"); err == nil && s.Value != "" {
			if dec, err := security.Decrypt(s.Value); err == nil {
				webhookSecret = dec
			} else {
				webhookSecret = s.Value
			}
		}
	}
	// Without a secret nothing proves the sender is GitHub, so nothing is accepted.
	if webhookSecret == "" || !verifySignature(webhookSecret, body, sig) {
		http.Error(w, "invalid or missing signature", http.StatusUnauthorized)
		return
	}
	r = r.WithContext(orchestrator.WithAuditActor(r.Context(), orchestrator.AuditActor{ID: "github", Name: "GitHub"}))

	if event == "ping" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"zen":     "Responsive and modular infrastructure by Takō.",
			"hook_id": 1029384,
			"status":  "ok",
		})
		return
	}

	if event == "installation" {
		var instPayload struct {
			Action       string `json:"action"`
			Installation struct {
				ID int64 `json:"id"`
			} `json:"installation"`
		}
		if err := json.Unmarshal(body, &instPayload); err == nil {
			if instPayload.Action == "deleted" {
				var cfg GitHubAppConfig
				if err := json.Unmarshal([]byte(setting.Value), &cfg); err == nil {
					decryptGitHubAppConfig(&cfg)
					removeGitHubInstallation(r.Context(), orch, &cfg, instPayload.Installation.ID)
				}
			} else if instPayload.Installation.ID > 0 {
				if setting.Value != "" {
					var cfg GitHubAppConfig
					if err := json.Unmarshal([]byte(setting.Value), &cfg); err == nil {
						decryptGitHubAppConfig(&cfg)
						cfg.InstallationID = &instPayload.Installation.ID
						cfgJSON, _ := cfg.MarshalSealed()
						_, _ = orch.Queries().SetSetting(r.Context(), db.SetSettingParams{
							Key:   "github_app_config",
							Value: string(cfgJSON),
						})
						if _, err := syncGitHubInstallationRepos(r.Context(), orch, &cfg); err != nil {
							refuseWebhookSync(w, err)
							return
						}
					}
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "event": "installation", "action": instPayload.Action})
			return
		}
	}

	if event == "installation_repositories" {
		if setting.Value != "" {
			var cfg GitHubAppConfig
			if err := json.Unmarshal([]byte(setting.Value), &cfg); err == nil {
				decryptGitHubAppConfig(&cfg)
				if _, err := syncGitHubInstallationRepos(r.Context(), orch, &cfg); err != nil {
					refuseWebhookSync(w, err)
					return
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "event": "installation_repositories"})
		return
	}

	if event == "push" {
		var pushPayload struct {
			Ref        string `json:"ref"`
			After      string `json:"after"`
			Deleted    bool   `json:"deleted"`
			Repository struct {
				CloneURL string `json:"clone_url"`
				HTMLURL  string `json:"html_url"`
				FullName string `json:"full_name"`
			} `json:"repository"`
			Commits []struct {
				ID       string   `json:"id"`
				Message  string   `json:"message"`
				Added    []string `json:"added"`
				Modified []string `json:"modified"`
				Removed  []string `json:"removed"`
			} `json:"commits"`
			HeadCommit struct {
				ID       string   `json:"id"`
				Message  string   `json:"message"`
				Added    []string `json:"added"`
				Modified []string `json:"modified"`
				Removed  []string `json:"removed"`
			} `json:"head_commit"`
		}

		if err := json.Unmarshal(body, &pushPayload); err == nil {
			if pushPayload.Deleted {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"received": true,
					"event":    event,
					"ignored":  "deleted",
				})
				return
			}

			isTagPush := strings.HasPrefix(pushPayload.Ref, "refs/tags/")
			refName := strings.TrimPrefix(pushPayload.Ref, "refs/heads/")
			if isTagPush {
				refName = strings.TrimPrefix(pushPayload.Ref, "refs/tags/")
			}

			commitHash := strings.TrimSpace(pushPayload.HeadCommit.ID)
			if commitHash == "" {
				after := strings.TrimSpace(pushPayload.After)
				if after != "" && strings.Trim(after, "0") != "" {
					commitHash = after
				}
			}

			// Collect deduplicated changed files across commits + head_commit
			changedSet := make(map[string]struct{})
			var changedFiles []string
			addFiles := func(files []string) {
				for _, f := range files {
					f = strings.TrimSpace(f)
					if f == "" {
						continue
					}
					if _, exists := changedSet[f]; !exists {
						changedSet[f] = struct{}{}
						changedFiles = append(changedFiles, f)
					}
				}
			}
			for _, c := range pushPayload.Commits {
				addFiles(c.Added)
				addFiles(c.Modified)
				addFiles(c.Removed)
			}
			addFiles(pushPayload.HeadCommit.Added)
			addFiles(pushPayload.HeadCommit.Modified)
			addFiles(pushPayload.HeadCommit.Removed)

			// Match services in database
			services, err := orch.Queries().ListAllServices(r.Context())
			if err == nil {
				deployedList, skippedList := []map[string]any{}, []map[string]any{}
				pushed := githubRepoKey(pushPayload.Repository.FullName)
				if pushed == "" || reposWithoutAutoDeploy(r.Context(), orch)[pushed] {
					services = nil
				}

				for _, s := range services {
					if githubRepoKey(s.Repository) != pushed {
						continue
					}

					// Nobody has configured or deployed it yet; the first deploy is a person's decision.
					if waiting, err := orch.AwaitsFirstDeploy(r.Context(), s); err != nil || waiting {
						reason := "Skipped: the service has not been deployed yet"
						if err != nil {
							reason = "Skipped: could not tell whether the service was deployed: " + err.Error()
						}
						skippedList = append(skippedList, map[string]any{"serviceId": s.ID, "deploymentId": "", "reason": reason})
						continue
					}

					triggerType := strings.ToLower(strings.TrimSpace(s.TriggerType))
					if triggerType == "" {
						triggerType = "push"
					}

					if isTagPush {
						if triggerType != "tag" {
							continue
						}
						tagPat := strings.TrimSpace(s.TagPattern)
						if tagPat != "" && !matchGlobPath(tagPat, refName) {
							continue
						}
						dep, depErr := orch.TriggerPushDeploy(r.Context(), s.ID, refName, commitHash)
						if depErr == nil {
							_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
								Action:     "github_tag_deploy",
								TargetType: "service",
								TargetID:   s.ID,
								TargetName: s.Name,
								Metadata: map[string]any{
									"tag":        refName,
									"commitHash": commitHash,
								},
							})
							deployedList = append(deployedList, map[string]any{
								"serviceId":    s.ID,
								"deploymentId": dep.ID,
								"tag":          refName,
							})
						}
						continue
					}

					// Branch push
					if triggerType == "tag" {
						continue
					}
					if s.Branch != "" && s.Branch != refName {
						continue
					}

					var watchPaths []string
					if s.WatchPaths != "" {
						_ = json.Unmarshal([]byte(s.WatchPaths), &watchPaths)
					}
					watchPaths = orchestrator.NormalizeWatchPaths(watchPaths)

					if len(watchPaths) > 0 && len(changedFiles) > 0 {
						matched := false
						for _, f := range changedFiles {
							for _, pat := range watchPaths {
								if matchGlobPath(pat, f) {
									matched = true
									break
								}
							}
							if matched {
								break
							}
						}
						if !matched {
							reason := fmt.Sprintf("Skipped: no changed files matched watch paths [%s]", strings.Join(watchPaths, ", "))
							skipDep, skipErr := orch.RecordSkippedDeployment(r.Context(), s.ID, refName, commitHash, pushPayload.HeadCommit.Message, "github-webhook", reason)
							depID := ""
							if skipErr == nil && skipDep != nil {
								depID = skipDep.ID
							}
							skippedList = append(skippedList, map[string]any{
								"serviceId":    s.ID,
								"deploymentId": depID,
								"reason":       reason,
							})
							continue
						}
					}

					// Trigger automated deployment
					dep, depErr := orch.TriggerPushDeploy(r.Context(), s.ID, refName, commitHash)
					if depErr == nil {
						deployedList = append(deployedList, map[string]any{
							"serviceId":    s.ID,
							"deploymentId": dep.ID,
						})
					}
				}

				if len(deployedList) > 0 || len(skippedList) > 0 {
					resp := map[string]any{
						"deployed":    len(deployedList) > 0,
						"deployments": deployedList,
						"skipped":     skippedList,
					}
					if len(deployedList) > 0 {
						resp["serviceId"] = deployedList[0]["serviceId"]
						resp["deploymentId"] = deployedList[0]["deploymentId"]
					}
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(resp)
					return
				}
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"received": true,
		"event":    event,
	})
}

// matchGlobPath matches a path or tag against a glob pattern supporting '*', '?', and '**'.
func matchGlobPath(pattern, target string) bool {
	p := strings.TrimPrefix(strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(pattern), "\\", "/"), "./"), "/")
	t := strings.TrimPrefix(strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(target), "\\", "/"), "./"), "/")
	if p == "" {
		return false
	}
	pSegs := strings.Split(p, "/")
	tSegs := strings.Split(t, "/")
	return matchGlobSegments(pSegs, tSegs)
}

func matchGlobSegments(pSegs, tSegs []string) bool {
	for len(pSegs) > 0 {
		if pSegs[0] == "**" {
			// Collapse consecutive "**" segments
			for len(pSegs) > 1 && pSegs[1] == "**" {
				pSegs = pSegs[1:]
			}
			if len(pSegs) == 1 {
				return true
			}
			// "**" matches zero or more target segments
			for i := 0; i <= len(tSegs); i++ {
				if matchGlobSegments(pSegs[1:], tSegs[i:]) {
					return true
				}
			}
			return false
		}
		if len(tSegs) == 0 {
			return false
		}
		if !matchGlobSingleSegment(pSegs[0], tSegs[0]) {
			return false
		}
		pSegs = pSegs[1:]
		tSegs = tSegs[1:]
	}
	return len(tSegs) == 0
}

func matchGlobSingleSegment(pattern, value string) bool {
	p := []rune(pattern)
	v := []rune(value)
	pi, vi := 0, 0
	starIdx, matchIdx := -1, 0
	for vi < len(v) {
		if pi < len(p) && (p[pi] == '?' || p[pi] == v[vi]) {
			pi++
			vi++
		} else if pi < len(p) && p[pi] == '*' {
			starIdx = pi
			matchIdx = vi
			pi++
		} else if starIdx != -1 {
			pi = starIdx + 1
			matchIdx++
			vi = matchIdx
		} else {
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}

func verifySignature(secret string, body []byte, signature string) bool {
	return gh.VerifySignature(secret, body, signature)
}

func decryptGitHubAppConfig(cfg *GitHubAppConfig) {
	if cfg == nil {
		return
	}
	if dec, err := security.Decrypt(cfg.ClientSecret); err == nil {
		cfg.ClientSecret = dec
	}
	if dec, err := security.Decrypt(cfg.WebhookSecret); err == nil {
		cfg.WebhookSecret = dec
	}
	if dec, err := security.Decrypt(cfg.PrivateKey); err == nil {
		cfg.PrivateKey = dec
	}
}

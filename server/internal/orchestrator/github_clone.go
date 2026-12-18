package orchestrator

import (
	"context"
	"encoding/json"
	"log"
	"strings"

	"gettako.dev/tako/internal/github"
	"gettako.dev/tako/internal/security"
)

// AuthenticatedCloneURL returns repo with a short-lived GitHub App installation token
// when repo is a github.com repository the connected app can access. Any other URL, and
// any failure to mint a token, returns repo unchanged so public repositories still clone.
// The token is never stored; callers pass the result straight to the agent.
func (o *Orchestrator) AuthenticatedCloneURL(ctx context.Context, repo string) string {
	fullName := github.RepoFullName(repo)
	if fullName == "" {
		return repo
	}
	cfgRow, err := o.queries.GetSetting(ctx, "github_app_config")
	if err != nil || cfgRow.Value == "" {
		return repo
	}
	var cfg github.AppConfig
	if json.Unmarshal([]byte(cfgRow.Value), &cfg) != nil || !cfg.Connected || cfg.AppID == 0 {
		return repo
	}
	if dec, err := security.Decrypt(cfg.PrivateKey); err == nil {
		cfg.PrivateKey = dec
	}

	reposRow, err := o.queries.GetSetting(ctx, "synced_repos")
	if err != nil {
		return repo
	}
	var synced []struct {
		FullName       string `json:"fullName"`
		InstallationID int64  `json:"installationId"`
	}
	if json.Unmarshal([]byte(reposRow.Value), &synced) != nil {
		return repo
	}
	var installationID int64
	for _, s := range synced {
		if strings.EqualFold(s.FullName, fullName) && s.InstallationID > 0 {
			installationID = s.InstallationID
			break
		}
	}
	if installationID == 0 {
		return repo
	}

	token, err := github.InstallationToken(ctx, cfg.AppID, cfg.PrivateKey, installationID)
	if err != nil {
		log.Printf("[orchestrator] github installation token for %s failed: %v", fullName, err)
		return repo
	}
	return github.WithToken(repo, token)
}

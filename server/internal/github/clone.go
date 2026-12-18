package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// APIBaseURL is the GitHub REST API root. Tests point it at a local server.
var APIBaseURL = "https://api.github.com"

// InstallationToken mints a short-lived access token for one installation of the app.
func InstallationToken(ctx context.Context, appID int64, privateKeyPEM string, installationID int64) (string, error) {
	jwt, err := CreateAppJWT(appID, privateKeyPEM)
	if err != nil {
		return "", err
	}
	endpoint := fmt.Sprintf("%s/app/installations/%d/access_tokens", APIBaseURL, installationID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+jwt)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("github returned %s for installation token", resp.Status)
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Token == "" {
		return "", fmt.Errorf("github returned no installation token")
	}
	return out.Token, nil
}

// RepoFullName returns "owner/repo" for an https github.com repository URL, or "" for any other URL.
func RepoFullName(repoURL string) string {
	u, err := url.Parse(strings.TrimSpace(repoURL))
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Hostname(), "github.com") || u.User != nil {
		return ""
	}
	parts := strings.Split(strings.Trim(strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git"), "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return ""
	}
	return parts[0] + "/" + parts[1]
}

// WithToken returns repoURL with the installation token as its HTTP credentials.
func WithToken(repoURL, token string) string {
	u, err := url.Parse(strings.TrimSpace(repoURL))
	if err != nil || token == "" {
		return repoURL
	}
	u.User = url.UserPassword("x-access-token", token)
	return u.String()
}

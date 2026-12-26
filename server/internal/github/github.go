// Package github integrates with the GitHub App Manifest flow, webhook signatures,
// and RS256 JWT generation for repository cloning and commit deployments.
package github

import (
	"context"
	"crypto"
	"crypto/hmac"
	crand "crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Manifest represents the JSON structure posted to GitHub to register a new App via Manifest flow.
type Manifest struct {
	Name               string            `json:"name"`
	Description        string            `json:"description,omitempty"`
	URL                string            `json:"url"`
	HookAttributes     HookAttributes    `json:"hook_attributes"`
	RedirectURL        string            `json:"redirect_url"`
	CallbackURLs       []string          `json:"callback_urls,omitempty"`
	SetupURL           string            `json:"setup_url,omitempty"`
	SetupOnUpdate      bool              `json:"setup_on_update,omitempty"`
	Public             bool              `json:"public"`
	DefaultPermissions map[string]string `json:"default_permissions"`
	DefaultEvents      []string          `json:"default_events"`
}

// HookAttributes specifies webhook settings for the GitHub App.
type HookAttributes struct {
	URL    string `json:"url"`
	Active bool   `json:"active"`
	Secret string `json:"secret,omitempty"`
}

// ConvertManifestRequest holds the temporary code from GitHub to exchange for app credentials.
type ConvertManifestRequest struct {
	Code string `json:"code"`
}

// Owner represents the user or organization account owning the GitHub App.
type Owner struct {
	Login     string `json:"login"`
	AvatarURL string `json:"avatarUrl,omitempty"`
	Type      string `json:"type,omitempty"`
	HTMLURL   string `json:"htmlUrl,omitempty"`
}

// Installation represents a repository installation of the GitHub App.
type Installation struct {
	ID                  int64  `json:"id"`
	Account             Owner  `json:"account"`
	RepositorySelection string `json:"repositorySelection,omitempty"`
	InstalledAt         string `json:"installedAt,omitempty"`
}

// AppConfig stores the credentials and state of an enrolled GitHub App.
type AppConfig struct {
	AppID          int64          `json:"appId"`
	Slug           string         `json:"slug"`
	Name           string         `json:"name"`
	ClientID       string         `json:"clientId"`
	ClientSecret   string         `json:"clientSecret,omitempty"`
	WebhookSecret  string         `json:"webhookSecret,omitempty"`
	PrivateKey     string         `json:"privateKey,omitempty"`
	Owner          Owner          `json:"owner"`
	HTMLURL        string         `json:"htmlUrl"`
	InstallURL     string         `json:"installUrl"`
	InstallationID *int64         `json:"installationId,omitempty"`
	Installations  []Installation `json:"installations,omitempty"`
	Connected      bool           `json:"connected"`
	// SetupOnUpdate says GitHub returns to Tako after every install and change. False also means
	// unknown, as GitHub does not tell. Up to v0.6.5 it was stored as "setupOnUpdate", for apps with
	// a setup URL that GitHub answers with an error page, so that name is not read (#399).
	SetupOnUpdate bool   `json:"returnsToSettings,omitempty"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

// AppPublicResponse contains public-safe metadata of the GitHub App, omitting secrets and private keys.
type AppPublicResponse struct {
	AppID          int64          `json:"appId"`
	Slug           string         `json:"slug"`
	Name           string         `json:"name"`
	ClientID       string         `json:"clientId"`
	Owner          Owner          `json:"owner"`
	HTMLURL        string         `json:"htmlUrl"`
	InstallURL     string         `json:"installUrl"`
	InstallationID *int64         `json:"installationId,omitempty"`
	Installations  []Installation `json:"installations,omitempty"`
	Connected      bool           `json:"connected"`
	CreatedAt      string         `json:"createdAt"`
	UpdatedAt      string         `json:"updatedAt"`
}

// SettingsURL is the page on GitHub where the owner of the app changes its settings.
func (c *AppConfig) SettingsURL() string {
	if c.Slug == "" {
		return ""
	}
	path := "settings/apps/" + url.PathEscape(c.Slug)
	if strings.EqualFold(c.Owner.Type, "Organization") {
		path = "organizations/" + url.PathEscape(c.Owner.Login) + "/" + path
	}
	return "https://github.com/" + path
}

// ToPublicResponse converts an internal AppConfig into a public-safe response struct.
func ToPublicResponse(c *AppConfig) AppPublicResponse {
	if c == nil {
		return AppPublicResponse{Connected: false}
	}
	name := c.Name
	if name == "" {
		name = "Tako"
	}
	return AppPublicResponse{
		AppID:          c.AppID,
		Slug:           c.Slug,
		Name:           name,
		ClientID:       c.ClientID,
		Owner:          c.Owner,
		HTMLURL:        c.HTMLURL,
		InstallURL:     c.InstallURL,
		InstallationID: c.InstallationID,
		Installations:  c.Installations,
		Connected:      c.Connected,
		CreatedAt:      c.CreatedAt,
		UpdatedAt:      c.UpdatedAt,
	}
}

// VerifySignature checks the HMAC-SHA256 signature for GitHub Webhook requests.
func VerifySignature(secret string, body []byte, signature string) bool {
	if !strings.HasPrefix(signature, "sha256=") {
		return false
	}
	expectedMAC := strings.TrimPrefix(signature, "sha256=")
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	actualMAC := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(actualMAC), []byte(expectedMAC))
}

// CreateAppJWT signs a JSON Web Token using the GitHub App's RSA Private Key.
func CreateAppJWT(appID int64, privateKeyPEM string) (string, error) {
	block, _ := pem.Decode([]byte(privateKeyPEM))
	if block == nil {
		return "", fmt.Errorf("failed to decode PEM block containing private key")
	}

	var privKey *rsa.PrivateKey
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		privKey = key
	} else if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		var ok bool
		privKey, ok = key.(*rsa.PrivateKey)
		if !ok {
			return "", fmt.Errorf("PKCS#8 key is not an RSA private key")
		}
	} else {
		return "", fmt.Errorf("failed to parse private key as PKCS#1 or PKCS#8: %v", err)
	}

	headerJSON, err := json.Marshal(map[string]string{
		"alg": "RS256",
		"typ": "JWT",
	})
	if err != nil {
		return "", err
	}
	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)

	now := time.Now().Unix()
	payloadJSON, err := json.Marshal(map[string]any{
		"iat": now - 60,
		"exp": now + 600,
		"iss": fmt.Sprintf("%d", appID),
	})
	if err != nil {
		return "", err
	}
	payloadB64 := base64.RawURLEncoding.EncodeToString(payloadJSON)

	signingInput := headerB64 + "." + payloadB64
	hashed := sha256.Sum256([]byte(signingInput))

	sig, err := rsa.SignPKCS1v15(crand.Reader, privKey, crypto.SHA256, hashed[:])
	if err != nil {
		return "", fmt.Errorf("failed to sign JWT: %w", err)
	}
	sigB64 := base64.RawURLEncoding.EncodeToString(sig)

	return signingInput + "." + sigB64, nil
}

// ExchangeManifestCode exchanges the GitHub App Manifest code for app credentials.
func ExchangeManifestCode(ctx context.Context, code string) (*AppConfig, error) {
	apiURL := fmt.Sprintf("%s/app-manifests/%s/conversions", APIBaseURL, url.PathEscape(code))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "Tako-Cloud")

	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to contact GitHub API: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("GitHub API returned status %d: %s", resp.StatusCode, body)
	}
	var ghResp struct {
		ID            int64  `json:"id"`
		Slug          string `json:"slug"`
		Name          string `json:"name"`
		ClientID      string `json:"client_id"`
		ClientSecret  string `json:"client_secret"`
		WebhookSecret string `json:"webhook_secret"`
		PEM           string `json:"pem"`
		HTMLURL       string `json:"html_url"`
		Owner         struct {
			Login     string `json:"login"`
			AvatarURL string `json:"avatar_url"`
			Type      string `json:"type"`
			HTMLURL   string `json:"html_url"`
		} `json:"owner"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ghResp); err != nil {
		return nil, fmt.Errorf("failed to decode the GitHub App: %w", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	slug := ghResp.Slug
	if slug == "" {
		slug = strings.ToLower(strings.ReplaceAll(ghResp.Name, " ", "-"))
	}
	appName := ghResp.Name
	if appName == "" {
		appName = "Tako"
	}
	return &AppConfig{
		AppID:         ghResp.ID,
		Slug:          slug,
		Name:          appName,
		ClientID:      ghResp.ClientID,
		ClientSecret:  ghResp.ClientSecret,
		WebhookSecret: ghResp.WebhookSecret,
		PrivateKey:    ghResp.PEM,
		Owner: Owner{
			Login:     ghResp.Owner.Login,
			AvatarURL: ghResp.Owner.AvatarURL,
			Type:      ghResp.Owner.Type,
			HTMLURL:   ghResp.Owner.HTMLURL,
		},
		HTMLURL:    ghResp.HTMLURL,
		InstallURL: fmt.Sprintf("https://github.com/apps/%s/installations/new", slug),
		Connected:  true,
		CreatedAt:  now,
		UpdatedAt:  now,
	}, nil
}

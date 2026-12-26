package api_test

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gettako.dev/tako/internal/github"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

// fakeGitHub answers the GitHub API calls Tako makes. repos holds the repositories per installation.
type fakeGitHub struct {
	repos  map[int64][]string
	login  map[int64]string // account of an installation, "acme" when not set
	broken string           // paths starting with this answer 500
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	f := &fakeGitHub{repos: map[int64][]string{}}

	page := func(r *http.Request, total int) (int, int) {
		size, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
		n, _ := strconv.Atoi(r.URL.Query().Get("page"))
		from := min((n-1)*size, total)
		return from, min(from+size, total)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var id int64
		switch path := r.URL.Path; {
		case f.broken != "" && strings.HasPrefix(path, f.broken):
			http.Error(w, "down", http.StatusInternalServerError)
		case path == "/app-manifests/real-code/conversions":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 7, "slug": "tako-x", "name": "Tako X", "pem": pemKey, "webhook_secret": "hook-secret",
				"owner": map[string]string{"login": "TakoAdmin"},
			})
		case path == "/app/installations":
			list := []map[string]any{}
			for id := range f.repos {
				login := f.login[id]
				if login == "" {
					login = "acme"
				}
				list = append(list, map[string]any{"id": id, "account": map[string]string{"login": login}, "suspended_at": nil})
			}
			_ = json.NewEncoder(w).Encode(list)
		case path == "/installation/repositories":
			_, _ = fmt.Sscanf(r.Header.Get("Authorization"), "Bearer token-%d", &id)
			from, to := page(r, len(f.repos[id]))
			list := []map[string]any{}
			for i, name := range f.repos[id][from:to] {
				list = append(list, map[string]any{"id": from + i + 1, "full_name": name, "name": name[strings.Index(name, "/")+1:]})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"total_count": len(f.repos[id]), "repositories": list})
		case path == "/app/hook/config":
			_, _ = w.Write([]byte(`{}`))
		default:
			if n, _ := fmt.Sscanf(path, "/app/installations/%d/access_tokens", &id); n != 1 {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprintf(w, `{"token":"token-%d"}`, id)
		}
	}))
	old := github.APIBaseURL
	github.APIBaseURL = srv.URL
	t.Cleanup(func() { github.APIBaseURL = old; srv.Close() })
	return f
}

type hubRig struct {
	t    *testing.T
	h    http.Handler
	orch *orchestrator.Orchestrator
	hub  *fakeGitHub
}

func newHubRig(t *testing.T) hubRig {
	h, orch := setupTestRouter(t)
	return hubRig{t, h, orch, newFakeGitHub(t)}
}

func (r hubRig) call(method, path, body string, headers ...string) (int, string) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	r.h.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

func (r hubRig) connect() {
	r.t.Helper()
	if code, body := r.call(http.MethodPost, "/api/v1/github/manifest/convert", `{"code":"real-code"}`); code != http.StatusCreated {
		r.t.Fatalf("connect = %d %s", code, body)
	}
}

func (r hubRig) push(repo string) (int, string) {
	return r.event("push", fmt.Sprintf(`{"ref":"refs/heads/main","repository":{"full_name":%q},"head_commit":{"id":"abc123"}}`, repo))
}

func (r hubRig) event(name, body string) (int, string) {
	mac := hmac.New(sha256.New, []byte("hook-secret"))
	mac.Write([]byte(body))
	return r.call(http.MethodPost, "/api/v1/webhooks/github", body,
		"X-GitHub-Event", name, "X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
}

func (r hubRig) gitService(id, repo string) {
	r.t.Helper()
	ctx := context.Background()
	_, _ = r.orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "node-hub", Name: "node-hub", IpAddress: "10.0.0.1", Status: "online"})
	_, _ = r.orch.Queries().CreateProject(ctx, db.CreateProjectParams{ID: "proj-hub", Name: "Hub", Slug: "hub", Environment: "production", Tags: "[]"})
	if _, err := r.orch.Queries().CreateService(ctx, db.CreateServiceParams{ID: id, ProjectID: "proj-hub", NodeID: "node-hub", Name: id, Slug: id, Type: "app", Status: "stopped", Repository: repo, Branch: "main", Ports: "[80]"}); err != nil {
		r.t.Fatal(err)
	}
}

func (r hubRig) deployed(id string) bool {
	r.t.Helper()
	deps, err := r.orch.Queries().ListDeploymentsByService(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}
	return len(deps) > 0
}

func (r hubRig) setting(key string) string {
	s, _ := r.orch.Queries().GetSetting(context.Background(), key)
	return s.Value
}

// member returns the Authorization header of a user who is not an admin.
func (r hubRig) member() []string {
	r.t.Helper()
	user, err := r.orch.Queries().CreateUser(context.Background(), db.CreateUserParams{ID: "usr-mira", Name: "Mira", Email: "mira@example.com", PasswordHash: "x", Role: "member"})
	if err != nil {
		r.t.Fatal(err)
	}
	r.orch.RegisterUserSession("member-token", user)
	return []string{"Authorization", "Bearer member-token"}
}

func TestManifestConvertNeedsAnAdminAndARealCode(t *testing.T) {
	r := newHubRig(t)
	r.connect()
	before := r.setting("github_app_config")
	member := r.member()
	for _, code := range []string{"test-x", "mock-x"} {
		if status, body := r.call(http.MethodPost, "/api/v1/github/manifest/convert", `{"code":"`+code+`"}`); status != http.StatusBadRequest {
			t.Errorf("code %s = %d %s, want 400", code, status, body)
		}
	}
	if status, _ := r.call(http.MethodPost, "/api/v1/github/manifest/convert", `{"code":"real-code"}`, member...); status != http.StatusForbidden {
		t.Errorf("convert as a member = %d, want 403", status)
	}
	if status, _ := r.call(http.MethodDelete, "/api/v1/github/app", "", member...); status != http.StatusForbidden {
		t.Errorf("disconnect as a member = %d, want 403", status)
	}
	if r.setting("github_app_config") != before {
		t.Error("the stored GitHub App changed")
	}
}

func TestWebhookWithoutASecretIsRefused(t *testing.T) {
	r := newHubRig(t)
	r.gitService("svc", "https://github.com/acme/app")
	if code, body := r.push("acme/app"); code != http.StatusUnauthorized || r.deployed("svc") {
		t.Fatalf("push without a configured secret = %d %s, deployed %v", code, body, r.deployed("svc"))
	}
}

func TestPushMatchesTheExactRepository(t *testing.T) {
	r := newHubRig(t)
	r.connect()
	same := map[string]string{
		"https":  "https://github.com/acme/app",
		"dotgit": "https://github.com/Acme/App.git",
		"ssh":    "git@github.com:acme/app.git",
		"bare":   "acme/app",
	}
	other := map[string]string{
		"longer-owner": "https://github.com/big-acme/app",
		"longer-name":  "https://github.com/acme/app-two",
		"nested":       "https://gitlab.com/acme/app",
	}
	for id, repo := range same {
		r.gitService(id, repo)
	}
	for id, repo := range other {
		r.gitService(id, repo)
	}
	if code, body := r.push("acme/app"); code != http.StatusOK {
		t.Fatalf("push = %d %s", code, body)
	}
	for id, repo := range same {
		if !r.deployed(id) {
			t.Errorf("%s was not deployed", repo)
		}
	}
	for id, repo := range other {
		if r.deployed(id) {
			t.Errorf("%s was deployed by a push to acme/app", repo)
		}
	}
}

func TestSyncReadsEveryPageAndKeepsReposOnFailure(t *testing.T) {
	r := newHubRig(t)
	for i := range 205 {
		r.hub.repos[1] = append(r.hub.repos[1], fmt.Sprintf("acme/repo-%d", i))
	}
	r.connect()
	const sync = "/api/v1/github/installations/sync"
	if code, body := r.call(http.MethodPost, sync, `{}`); code != http.StatusOK || strings.Count(body, `"fullName"`) != 205 {
		t.Fatalf("sync = %d with %d repositories, want 205", code, strings.Count(body, `"fullName"`))
	}
	before := r.setting("synced_repos")
	for _, path := range []string{"/app/installations", "/app/installations/1/access_tokens", "/installation/repositories"} {
		r.hub.broken = path
		if code, body := r.call(http.MethodPost, sync, `{}`); code != http.StatusBadGateway {
			t.Errorf("sync with %s down = %d %s, want 502", path, code, body)
		}
		if r.setting("synced_repos") != before {
			t.Fatalf("sync with %s down changed the stored repositories", path)
		}
	}
	r.hub.broken, r.hub.repos = "", map[int64][]string{}
	if code, _ := r.call(http.MethodPost, sync, `{}`); code != http.StatusOK || r.setting("synced_repos") != "[]" {
		t.Errorf("sync after the app was uninstalled = %d, stored %s", code, r.setting("synced_repos"))
	}
}

func TestAutoDeployOffSurvivesSyncAndStopsPushes(t *testing.T) {
	r := newHubRig(t)
	r.hub.repos[1] = []string{"acme/app", "acme/web"}
	r.connect()
	r.gitService("app", "https://github.com/acme/app")
	r.gitService("web", "https://github.com/acme/web")
	if _, err := r.orch.Queries().SetSetting(context.Background(), db.SetSettingParams{Key: "synced_repos", Value: `[{"fullName":"acme/app","autoDeploy":false}]`}); err != nil {
		t.Fatal(err)
	}
	if code, body := r.call(http.MethodPost, "/api/v1/github/installations/sync", `{}`); code != http.StatusOK {
		t.Fatalf("sync = %d %s", code, body)
	}
	r.push("acme/app")
	r.push("acme/web")
	if r.deployed("app") || !r.deployed("web") {
		t.Errorf("deployed app %v, web %v; want only web", r.deployed("app"), r.deployed("web"))
	}
}

func TestMembersDoNotSeeAdminSettings(t *testing.T) {
	r := newHubRig(t)
	for key, value := range map[string]string{
		"user_invites":      `[{"id":"i","email":"new@example.com","token":"invite-token"}]`,
		"platform_settings": `{"platformName":"Tako","webhookUrl":"https://discord.example/hook-token"}`,
		"node_files":        `{"a":"internal-file"}`,
	} {
		if _, err := r.orch.Queries().SetSetting(context.Background(), db.SetSettingParams{Key: key, Value: value}); err != nil {
			t.Fatal(err)
		}
	}
	member := r.member()
	code, body := r.call(http.MethodGet, "/api/v1/settings", "", member...)
	if code != http.StatusOK || !strings.Contains(body, `"platformName":"Tako"`) {
		t.Fatalf("settings as a member = %d %s", code, body)
	}
	_, one := r.call(http.MethodGet, "/api/v1/settings/platform_settings", "", member...)
	for _, leak := range []string{"invite-token", "hook-token", "internal-file"} {
		if strings.Contains(body+one, leak) {
			t.Errorf("a member can read %s", leak)
		}
	}
	if code, _ := r.call(http.MethodGet, "/api/v1/settings/user_invites", "", member...); code != http.StatusForbidden {
		t.Errorf("invites as a member = %d, want 403", code)
	}
	if _, body := r.call(http.MethodGet, "/api/v1/settings", ""); !strings.Contains(body, "invite-token") {
		t.Error("an admin no longer sees the invites")
	}
}

// #397: nobody has configured the service yet, so a push must not deploy it.
func TestPushWaitsForTheFirstDeploy(t *testing.T) {
	r := newHubRig(t)
	r.connect()
	r.gitService("fresh", "https://github.com/acme/app")
	setStatus := func(status string) {
		if _, err := r.orch.DB().Exec("UPDATE services SET status = ? WHERE id = 'fresh'", status); err != nil {
			t.Fatal(err)
		}
	}
	setStatus("not_deployed")
	for _, trigger := range []string{"push", "tag"} {
		if _, err := r.orch.DB().Exec("UPDATE services SET trigger_type = ? WHERE id = 'fresh'", trigger); err != nil {
			t.Fatal(err)
		}
		if code, body := r.push("acme/app"); code != http.StatusOK || !strings.Contains(body, "has not been deployed yet") {
			t.Errorf("%s: push = %d %s", trigger, code, body)
		}
		if r.deployed("fresh") {
			t.Fatalf("%s: a push made a deployment before the first deploy", trigger)
		}
	}
	if _, err := r.orch.DB().Exec("UPDATE services SET trigger_type = 'push' WHERE id = 'fresh'"); err != nil {
		t.Fatal(err)
	}
	setStatus("healthy")
	if r.push("acme/app"); !r.deployed("fresh") {
		t.Error("a push after the first deploy did nothing")
	}
}

// #399: an app that already serves one organization is installed on another. Both the webhook and
// the return to Tako take it in, in any order and more than once.
func TestInstallingTheAppOnAnotherOrganization(t *testing.T) {
	const sync = "/api/v1/github/installations/sync"
	const created = `{"action":"created","installation":{"id":2}}`
	accounts := func(r hubRig) string {
		var repos, providers []map[string]any
		_ = json.Unmarshal([]byte(r.setting("synced_repos")), &repos)
		_ = json.Unmarshal([]byte(r.setting("git_providers")), &providers)
		var names []string
		for _, repo := range repos {
			names = append(names, fmt.Sprint(repo["fullName"]))
		}
		for _, p := range providers {
			names = append(names, fmt.Sprint(p["username"]))
		}
		slices.Sort(names)
		return strings.Join(names, " ")
	}
	for name, steps := range map[string][]string{
		"webhook only": {"hook"}, "return only": {"sync"}, "webhook, then return twice": {"hook", "sync", "sync"}, "return, then webhook": {"sync", "hook"},
	} {
		r := newHubRig(t)
		r.hub.repos[1] = []string{"acme/app"}
		r.connect()
		r.hub.repos[2], r.hub.login = []string{"newco/site"}, map[int64]string{2: "NewCo"}
		for _, step := range steps {
			send := func() (int, string) { return r.call(http.MethodPost, sync, `{}`) }
			if step == "hook" {
				send = func() (int, string) { return r.event("installation", created) }
			}
			code, body := send()
			if code != http.StatusOK {
				t.Errorf("%s: %s = %d %s", name, step, code, body)
			}
		}
		if got := accounts(r); got != "NewCo acme acme/app newco/site" {
			t.Errorf("%s: stored %q", name, got)
		}
	}

	// GitHub not answering for the new organization costs the first one nothing, is reported to
	// both callers, and the next try completes.
	r := newHubRig(t)
	r.hub.repos[1] = []string{"acme/app"}
	r.connect()
	r.hub.repos[2], r.hub.login = []string{"newco/site"}, map[int64]string{2: "NewCo"}
	r.hub.broken = "/app/installations/2/access_tokens"
	if code, body := r.call(http.MethodPost, sync, `{}`); code != http.StatusBadGateway || !strings.Contains(body, "NewCo") {
		t.Errorf("sync = %d %s", code, body)
	}
	for _, event := range []string{"installation", "installation_repositories"} {
		if code, body := r.event(event, created); code != http.StatusBadGateway || !strings.Contains(body, "NewCo") {
			t.Errorf("%s webhook = %d %s, want a failed delivery", event, code, body)
		}
	}
	if got := accounts(r); got != "acme acme/app" {
		t.Errorf("after the failure: stored %q", got)
	}
	r.hub.broken = ""
	if code, body := r.event("installation", created); code != http.StatusOK || accounts(r) != "NewCo acme acme/app newco/site" {
		t.Errorf("retry = %d %s, stored %q", code, body, accounts(r))
	}
}

// #399: the console explains the missing setting of an older app, so it has to know which app that
// is and where its settings are.
func TestProvidersSayWhetherGitHubReturnsAfterAnUpdate(t *testing.T) {
	r := newHubRig(t)
	r.hub.repos[1] = []string{"acme/app"}
	provider := func() map[string]any {
		t.Helper()
		if code, body := r.call(http.MethodPost, "/api/v1/github/installations/sync", `{}`); code != http.StatusOK {
			t.Fatalf("sync = %d %s", code, body)
		}
		var providers []map[string]any
		if err := json.Unmarshal([]byte(r.setting("git_providers")), &providers); err != nil || len(providers) != 1 {
			t.Fatalf("providers = %v, %v", providers, err)
		}
		return providers[0]
	}
	r.connect()
	if p := provider(); p["setupOnUpdate"] != true {
		t.Errorf("app from the current manifest = %v", p)
	}

	// An app from v0.6.5 or older: it has the setup URL that strands the operator on GitHub.
	var stored map[string]any
	if err := json.Unmarshal([]byte(r.setting("github_app_config")), &stored); err != nil {
		t.Fatal(err)
	}
	delete(stored, "returnsToSettings")
	stored["setupOnUpdate"] = true
	old, _ := json.Marshal(stored)
	if _, err := r.orch.Queries().SetSetting(context.Background(), db.SetSettingParams{Key: "github_app_config", Value: string(old)}); err != nil {
		t.Fatal(err)
	}
	if p := provider(); p["setupOnUpdate"] != false || p["appSettingsUrl"] != "https://github.com/settings/apps/tako-x" {
		t.Errorf("older app = %v", p)
	}
}

// #447: uninstalling the app from one account wiped the repositories of every other one, and with
// them the auto deploys that were turned off.
func TestUninstallingFromOneAccountLeavesTheOthersAlone(t *testing.T) {
	r := newHubRig(t)
	r.hub.repos = map[int64][]string{1: {"acme/app", "acme/quiet"}, 2: {"newco/site"}}
	r.hub.login = map[int64]string{2: "NewCo"}
	r.connect()
	off := strings.Replace(r.setting("synced_repos"), `"autoDeploy":true`, `"autoDeploy":false`, -1)
	if _, err := r.orch.Queries().SetSetting(context.Background(), db.SetSettingParams{Key: "synced_repos", Value: off}); err != nil {
		t.Fatal(err)
	}
	r.hub.broken = "/" // the event says it all, GitHub is not asked
	uninstall := func(id int) (repos, config, providers string) {
		t.Helper()
		if code, body := r.event("installation", fmt.Sprintf(`{"action":"deleted","installation":{"id":%d}}`, id)); code != http.StatusOK {
			t.Fatalf("event = %d %s", code, body)
		}
		return r.setting("synced_repos"), r.setting("github_app_config"), r.setting("git_providers")
	}

	for _, id := range []int{99, 2} { // 99 is not one of ours
		repos, config, providers := uninstall(id)
		if !strings.Contains(repos, `"acme/app"`) || !strings.Contains(repos, `"acme/quiet"`) || strings.Contains(repos, "newco/site") != (id == 99) {
			t.Errorf("after %d: repositories %s", id, repos)
		}
		if strings.Contains(config, "NewCo") != (id == 99) || !strings.Contains(config, `"acme"`) || strings.Contains(providers, "NewCo") != (id == 99) {
			t.Errorf("after %d: config %s, providers %s", id, config, providers)
		}
	}
	if repos := r.setting("synced_repos"); strings.Count(repos, `"autoDeploy":false`) != 2 {
		t.Errorf("auto deploy is on again: %s", repos)
	}
	r.hub.broken = ""
	if url := r.orch.AuthenticatedCloneURL(context.Background(), "https://github.com/acme/app"); !strings.Contains(url, "token-1") {
		t.Errorf("a private repository of the other account is cloned from %s", url)
	}
	r.hub.broken = "/"
	if repos, config, _ := uninstall(1); repos != "[]" || strings.Contains(config, `"acme"`) {
		t.Errorf("after the last one: repositories %s, config %s", repos, config)
	}
}

package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
)

func TestMatchGlobPath(t *testing.T) {
	cases := []struct {
		pattern string
		target  string
		want    bool
	}{
		{"apps/api/**", "apps/api/main.go", true},
		{"apps/api/**", "apps/api/internal/handler/user.go", true},
		{"apps/api/**", "apps/web/index.tsx", false},
		{"packages/*/src/**", "packages/ui/src/button.tsx", true},
		{"packages/*/src/**", "packages/ui/src/nested/deep/a.ts", true},
		{"packages/*/src/**", "packages/a/b/src/file.ts", false},
		{"*.go", "main.go", true},
		{"*.go", "cmd/main.go", false},
		{"**/*.go", "cmd/server/main.go", true},
		{"**/*.go", "main.go", true},
		{"**/Dockerfile", "Dockerfile", true},
		{"**/Dockerfile", "services/api/Dockerfile", true},
		{"v*", "v1.2.3", true},
		{"v*", "release-1.0", false},
		{"v?.0.*", "v1.0.4", true},
		{"v?.0.*", "v10.0.4", false},
		{"./apps/api/**", "/apps/api/go.mod", true},
	}
	for _, tc := range cases {
		if got := matchGlobPath(tc.pattern, tc.target); got != tc.want {
			t.Errorf("matchGlobPath(%q, %q) = %v, want %v", tc.pattern, tc.target, got, tc.want)
		}
	}
}

const triggerWebhookSecret = "trigger-secret"

func signGitHubWebhook(r *http.Request, body []byte) {
	mac := hmac.New(sha256.New, []byte(triggerWebhookSecret))
	mac.Write(body)
	r.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
}

func TestServiceDeployTriggers_CRUDAndWebhookFlow(t *testing.T) {
	dbConn, err := store.OpenDB(filepath.Join(t.TempDir(), "triggers.db"))
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer dbConn.Close()
	if err := storetest.Migrate(dbConn); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(dbConn, bus, "test-secret")
	router := newTestRouter(t, dbConn, orch)
	ctx := context.Background()
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{Key: "github_webhook_secret", Value: triggerWebhookSecret})

	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "node-tr", Name: "master", Role: "leader", Status: "online"})
	proj, _ := orch.Queries().CreateProject(ctx, db.CreateProjectParams{
		ID: "proj-tr", Name: "Monorepo", Slug: "monorepo", Environment: "production", Status: "healthy", Tags: "[]",
	})

	// 1. Reject invalid triggerType on POST /api/v1/services
	badBody, _ := json.Marshal(map[string]any{
		"projectId":   proj.ID,
		"nodeId":      "node-tr",
		"name":        "Bad Trigger",
		"slug":        "bad-trigger",
		"type":        "app",
		"repository":  "https://github.com/acme/monorepo.git",
		"triggerType": "cron",
	})
	wBad := httptest.NewRecorder()
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/services", bytes.NewReader(badBody))
	reqBad.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(wBad, reqBad)
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid triggerType, got %d: %s", wBad.Code, wBad.Body.String())
	}

	// 2. Create push-triggered service with watchPaths (including whitespace/empty entries to normalize)
	apiBody, _ := json.Marshal(map[string]any{
		"projectId":   proj.ID,
		"nodeId":      "node-tr",
		"name":        "API App",
		"slug":        "api-app",
		"type":        "app",
		"repository":  "https://github.com/acme/monorepo.git",
		"branch":      "main",
		"watchPaths":  []string{"  apps/api/**  ", "", "   ", "packages/shared/**"},
		"triggerType": "push",
	})
	wCreate := httptest.NewRecorder()
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/v1/services", bytes.NewReader(apiBody))
	reqCreate.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(wCreate, reqCreate)
	if wCreate.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", wCreate.Code, wCreate.Body.String())
	}
	var apiSvc ServiceResponse
	_ = json.Unmarshal(wCreate.Body.Bytes(), &apiSvc)
	if apiSvc.TriggerType != "push" || len(apiSvc.WatchPaths) != 2 || apiSvc.WatchPaths[0] != "apps/api/**" || apiSvc.WatchPaths[1] != "packages/shared/**" {
		t.Fatalf("unexpected trigger fields on create: %+v", apiSvc)
	}

	// 3. Create tag-triggered service with tagPattern
	tagBody, _ := json.Marshal(map[string]any{
		"projectId":   proj.ID,
		"nodeId":      "node-tr",
		"name":        "Release Worker",
		"slug":        "release-worker",
		"type":        "app",
		"repository":  "https://github.com/acme/monorepo.git",
		"branch":      "main",
		"triggerType": "tag",
		"tagPattern":  "v*",
	})
	wTag := httptest.NewRecorder()
	reqTag := httptest.NewRequest(http.MethodPost, "/api/v1/services", bytes.NewReader(tagBody))
	reqTag.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(wTag, reqTag)
	if wTag.Code != http.StatusCreated {
		t.Fatalf("expected 201 for tag service, got %d: %s", wTag.Code, wTag.Body.String())
	}
	var tagSvc ServiceResponse
	_ = json.Unmarshal(wTag.Body.Bytes(), &tagSvc)
	if tagSvc.TriggerType != "tag" || tagSvc.TagPattern != "v*" {
		t.Fatalf("unexpected tag service response: %+v", tagSvc)
	}

	// Pushes do nothing before the first deploy.
	if _, err := orch.DB().Exec("UPDATE services SET status = 'healthy'"); err != nil {
		t.Fatal(err)
	}

	// 4. PATCH invalid triggerType -> 400; valid PATCH persists
	badPatch, _ := json.Marshal(map[string]any{"triggerType": "invalid"})
	wBadPatch := httptest.NewRecorder()
	reqBadPatch := httptest.NewRequest(http.MethodPatch, "/api/v1/services/"+apiSvc.ID, bytes.NewReader(badPatch))
	reqBadPatch.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(wBadPatch, reqBadPatch)
	if wBadPatch.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on PATCH invalid triggerType, got %d", wBadPatch.Code)
	}

	// Verify GET detail & list return persisted fields
	wGet := httptest.NewRecorder()
	router.ServeHTTP(wGet, httptest.NewRequest(http.MethodGet, "/api/v1/services/"+tagSvc.ID, nil))
	var gotTag ServiceResponse
	_ = json.Unmarshal(wGet.Body.Bytes(), &gotTag)
	if gotTag.TriggerType != "tag" || gotTag.TagPattern != "v*" {
		t.Fatalf("GET detail missing trigger fields: %+v", gotTag)
	}

	// 5. Webhook: push with deleted=true must be ignored
	deletedPush := []byte(`{
		"ref": "refs/heads/main",
		"deleted": true,
		"after": "0000000000000000000000000000000000000000",
		"repository": {"full_name": "acme/monorepo", "clone_url": "https://github.com/acme/monorepo.git"}
	}`)
	wDel := httptest.NewRecorder()
	reqDel := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader(deletedPush))
	signGitHubWebhook(reqDel, deletedPush)
	reqDel.Header.Set("X-GitHub-Event", "push")
	router.ServeHTTP(wDel, reqDel)
	if wDel.Code != http.StatusOK {
		t.Fatalf("expected 200 for deleted push, got %d", wDel.Code)
	}
	if deps, _ := orch.Queries().ListDeploymentsByService(ctx, apiSvc.ID); len(deps) != 0 {
		t.Fatalf("expected 0 deployments for deleted push, got %d", len(deps))
	}

	// 6. Webhook: branch push changing ONLY docs/README.md -> apiSvc skipped (status="skipped"), tagSvc ignored
	skipPush := []byte(`{
		"ref": "refs/heads/main",
		"after": "aaaa1111bbbb2222",
		"deleted": false,
		"repository": {"full_name": "acme/monorepo", "clone_url": "https://github.com/acme/monorepo.git"},
		"commits": [{"id": "aaaa1111bbbb2222", "message": "docs: update readme", "modified": ["docs/README.md"]}],
		"head_commit": {"id": "aaaa1111bbbb2222", "message": "docs: update readme", "modified": ["docs/README.md"]}
	}`)
	wSkip := httptest.NewRecorder()
	reqSkip := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader(skipPush))
	signGitHubWebhook(reqSkip, skipPush)
	reqSkip.Header.Set("X-GitHub-Event", "push")
	router.ServeHTTP(wSkip, reqSkip)
	if wSkip.Code != http.StatusOK {
		t.Fatalf("expected 200 for skipped push, got %d: %s", wSkip.Code, wSkip.Body.String())
	}
	var skipResp map[string]any
	_ = json.Unmarshal(wSkip.Body.Bytes(), &skipResp)
	skippedItems, _ := skipResp["skipped"].([]any)
	if list, ok := skipResp["deployments"].([]any); !ok || len(list) != 0 {
		t.Errorf("deployments = %v, want an empty list (#369)", skipResp["deployments"])
	}
	if len(skippedItems) != 1 {
		t.Fatalf("expected 1 skipped deployment in webhook response, got %+v", skipResp)
	}
	apiDeps, _ := orch.Queries().ListDeploymentsByService(ctx, apiSvc.ID)
	if len(apiDeps) != 1 || apiDeps[0].Status != "skipped" {
		t.Fatalf("expected 1 skipped deployment record for apiSvc, got %+v", apiDeps)
	}
	if !strings.Contains(apiDeps[0].Logs, "watch paths") {
		t.Fatalf("expected skip reason in deployment logs, got %q", apiDeps[0].Logs)
	}
	if !strings.Contains(apiDeps[0].Steps, `"Skipped"`) {
		t.Fatalf("expected Skipped step in deployment steps, got %s", apiDeps[0].Steps)
	}
	if tagDeps, _ := orch.Queries().ListDeploymentsByService(ctx, tagSvc.ID); len(tagDeps) != 0 {
		t.Fatalf("branch push must not deploy tag-triggered service, got %d", len(tagDeps))
	}

	// 7. Webhook: branch push changing apps/api/server.go -> deploys apiSvc
	matchPush := []byte(`{
		"ref": "refs/heads/main",
		"after": "cccc3333dddd4444",
		"deleted": false,
		"repository": {"full_name": "acme/monorepo", "clone_url": "https://github.com/acme/monorepo.git"},
		"commits": [{"id": "cccc3333dddd4444", "message": "feat(api): add endpoint", "added": ["apps/api/server.go"]}],
		"head_commit": {"id": "cccc3333dddd4444", "message": "feat(api): add endpoint", "added": ["apps/api/server.go"]}
	}`)
	wMatch := httptest.NewRecorder()
	reqMatch := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader(matchPush))
	signGitHubWebhook(reqMatch, matchPush)
	reqMatch.Header.Set("X-GitHub-Event", "push")
	router.ServeHTTP(wMatch, reqMatch)
	var matchResp map[string]any
	_ = json.Unmarshal(wMatch.Body.Bytes(), &matchResp)
	if matchResp["deployed"] != true || matchResp["serviceId"] != apiSvc.ID {
		t.Fatalf("expected apiSvc deployed on matching watch path, got %+v", matchResp)
	}

	// 8. Webhook: tag push mismatching pattern (beta-1 vs v*) -> ignored
	badTagPush := []byte(`{
		"ref": "refs/tags/beta-1",
		"after": "eeee5555ffff6666",
		"deleted": false,
		"repository": {"full_name": "acme/monorepo", "clone_url": "https://github.com/acme/monorepo.git"},
		"head_commit": {"id": "eeee5555ffff6666", "message": "beta tag"}
	}`)
	wBadTag := httptest.NewRecorder()
	reqBadTag := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader(badTagPush))
	signGitHubWebhook(reqBadTag, badTagPush)
	reqBadTag.Header.Set("X-GitHub-Event", "push")
	router.ServeHTTP(wBadTag, reqBadTag)
	if tagDeps, _ := orch.Queries().ListDeploymentsByService(ctx, tagSvc.ID); len(tagDeps) != 0 {
		t.Fatalf("expected 0 deployments for mismatched tag beta-1, got %d", len(tagDeps))
	}

	// 9. Webhook: tag push matching v* (refs/tags/v1.4.0) -> deploys tagSvc with branch="v1.4.0" and audit "github_tag_deploy"
	goodTagPush := []byte(`{
		"ref": "refs/tags/v1.4.0",
		"after": "1234567890abcdef",
		"deleted": false,
		"repository": {"full_name": "acme/monorepo", "clone_url": "https://github.com/acme/monorepo.git"},
		"head_commit": {"id": "1234567890abcdef", "message": "release v1.4.0"}
	}`)
	wGoodTag := httptest.NewRecorder()
	reqGoodTag := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github", bytes.NewReader(goodTagPush))
	signGitHubWebhook(reqGoodTag, goodTagPush)
	reqGoodTag.Header.Set("X-GitHub-Event", "push")
	router.ServeHTTP(wGoodTag, reqGoodTag)
	var goodTagResp map[string]any
	_ = json.Unmarshal(wGoodTag.Body.Bytes(), &goodTagResp)
	if goodTagResp["deployed"] != true || goodTagResp["serviceId"] != tagSvc.ID {
		t.Fatalf("expected tagSvc deployed on refs/tags/v1.4.0, got %+v", goodTagResp)
	}
	// Regression check for #244: only deployments marked as a push give way to a newer one.
	var pushes int
	if err := orch.DB().QueryRow("SELECT COUNT(*) FROM deployments WHERE trigger = 'push'").Scan(&pushes); err != nil || pushes != 2 {
		t.Fatalf("%d deployments marked as a push, want the branch and the tag one: %v", pushes, err)
	}
	tagDeps, _ := orch.Queries().ListDeploymentsByService(ctx, tagSvc.ID)
	if len(tagDeps) != 1 || tagDeps[0].Branch != "v1.4.0" || tagDeps[0].CommitHash != "1234567890abcdef" {
		t.Fatalf("expected tag deployment branch=v1.4.0 commit=1234567890abcdef, got %+v", tagDeps)
	}
	audits, _ := orch.Queries().ListAuditLogs(ctx, db.ListAuditLogsParams{Limit: 20, Offset: 0})
	foundTagAudit := false
	for _, a := range audits {
		if a.Action == "github_tag_deploy" && a.TargetID == tagSvc.ID {
			foundTagAudit = true
			break
		}
	}
	if !foundTagAudit {
		t.Fatalf("expected github_tag_deploy audit log for tagSvc")
	}
}

// A service that is deployed by hand stays connected, but neither a push nor a tag deploys it.
func TestNoTriggerDeploysOnlyByHand(t *testing.T) {
	conn, err := store.OpenDB(filepath.Join(t.TempDir(), "none.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := storetest.Migrate(conn); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(conn, events.NewBus(), "test-secret")
	router, ctx := newTestRouter(t, conn, orch), context.Background()
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{Key: "github_webhook_secret", Value: triggerWebhookSecret})
	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "node-n", Name: "master", Role: "leader", Status: "online"})
	proj, _ := orch.Queries().CreateProject(ctx, db.CreateProjectParams{ID: "proj-n", Name: "N", Slug: "n", Environment: "production", Status: "healthy", Tags: "[]"})
	send := func(method, path string, body []byte, sign bool) (int, map[string]any) {
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if sign {
			signGitHubWebhook(r, body)
			r.Header.Set("X-GitHub-Event", "push")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		var got map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &got)
		return w.Code, got
	}
	create, _ := json.Marshal(map[string]any{"projectId": proj.ID, "nodeId": "node-n", "name": "web", "slug": "web", "type": "app",
		"repository": "https://github.com/acme/web.git", "branch": "main", "triggerType": "none"})
	code, svc := send("POST", "/api/v1/services", create, false)
	if code != http.StatusCreated || svc["triggerType"] != "none" {
		t.Fatalf("create: %d %v", code, svc)
	}
	id := svc["id"].(string)
	if _, err := conn.Exec("UPDATE services SET status = 'healthy'"); err != nil {
		t.Fatal(err)
	}
	push := func(ref, commit string) map[string]any {
		body := []byte(`{"ref":"` + ref + `","after":"` + commit + `","repository":{"full_name":"acme/web","clone_url":"https://github.com/acme/web.git"},"head_commit":{"id":"` + commit + `","message":"m","modified":["a"]}}`)
		code, got := send("POST", "/api/v1/webhooks/github", body, true)
		if code != http.StatusOK {
			t.Fatalf("webhook: %d %v", code, got)
		}
		return got
	}
	push("refs/heads/main", "aaaa1111bbbb2222")
	push("refs/tags/v1.0.0", "aaaa1111bbbb2222")
	if deps, _ := orch.Queries().ListDeploymentsByService(ctx, id); len(deps) != 0 {
		t.Fatalf("deployed by itself: %+v", deps)
	}

	// Turning it on again deploys nothing until the next push.
	if code, got := send("PATCH", "/api/v1/services/"+id, []byte(`{"triggerType":"push"}`), false); code != http.StatusOK || got["triggerType"] != "push" {
		t.Fatalf("patch: %d %v", code, got)
	}
	if deps, _ := orch.Queries().ListDeploymentsByService(ctx, id); len(deps) != 0 {
		t.Fatalf("the switch deployed: %+v", deps)
	}
	if got := push("refs/heads/main", "cccc3333dddd4444"); got["deployed"] != true {
		t.Fatalf("the next push: %v", got)
	}
}

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"golang.org/x/crypto/ssh"
)

func TestADeployKeyReadsAPrivateRepository(t *testing.T) {
	conn, err := store.OpenDB(filepath.Join(t.TempDir(), "keys.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := storetest.Migrate(conn); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(conn, events.NewBus(), "test-secret")
	router, ctx := newTestRouter(t, conn, orch), context.Background()
	_, _ = orch.Queries().CreateNode(ctx, db.CreateNodeParams{ID: "n", Name: "n", Role: "leader", Status: "online"})
	_, _ = orch.Queries().CreateProject(ctx, db.CreateProjectParams{ID: "p", Name: "P", Slug: "p", Environment: "production", Status: "healthy", Tags: "[]"})
	call := func(method, path string, body any) (int, string) {
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	create := func(name, repo string) string {
		t.Helper()
		code, body := call("POST", "/services", map[string]any{"projectId": "p", "nodeId": "n", "name": name, "slug": name, "type": "app", "repository": repo, "branch": "main"})
		var svc ServiceResponse
		if err := json.Unmarshal([]byte(body), &svc); err != nil || code != 201 {
			t.Fatalf("%d %s", code, body)
		}
		return svc.ID
	}
	public := func(method, id string) string {
		t.Helper()
		code, body := call(method, "/services/"+id+"/deploy-key", nil)
		if code != 200 || strings.Contains(body, "PRIVATE") || strings.Contains(strings.ToLower(body), "privatekey") {
			t.Fatalf("%s: %d %s", method, code, body)
		}
		var got struct{ Key *orchestrator.DeployKey }
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatal(err)
		}
		if got.Key == nil {
			return ""
		}
		return got.Key.PublicKey
	}

	open := create("open", "https://github.com/acme/open.git")
	if got := public("GET", open); got != "" {
		t.Errorf("a public repository has a key: %s", got)
	}
	if code, body := call("POST", "/services/"+open+"/deploy-key", nil); code != 400 {
		t.Errorf("a key for https: %d %s", code, body)
	}

	id := create("web", "git@gitlab.com:acme/web.git")
	first := public("GET", id)
	if _, _, _, _, err := ssh.ParseAuthorizedKey([]byte(first)); err != nil || !strings.HasPrefix(first, "ssh-ed25519 ") {
		t.Fatalf("%q: %v", first, err)
	}
	var stored string
	if err := conn.QueryRow("SELECT private_key FROM service_deploy_keys WHERE service_id = ?", id).Scan(&stored); err != nil || strings.Contains(stored, "PRIVATE") {
		t.Fatalf("stored as %q: %v", stored, err)
	}
	second := public("POST", id)
	if second == first || public("GET", id) != second {
		t.Errorf("the key was not replaced")
	}
	if _, body := call("GET", "/services/"+id, nil); strings.Contains(body, "PRIVATE") {
		t.Error("the service shows its private key")
	}

	// The agent gets the private half of the newest key, and only for the deploy.
	tasks := make(chan *takov1.MasterTask, 4)
	orch.RegisterAgentSession("n", tasks)
	if code, body := call("POST", "/services/"+id+"/deploy", nil); code >= 300 {
		t.Fatalf("deploy: %d %s", code, body)
	}
	for {
		select {
		case task := <-tasks:
			deploy := task.GetDeploy()
			if deploy == nil {
				continue
			}
			signer, err := ssh.ParsePrivateKey([]byte(deploy.GetEnvVars()["_TAKO_DEPLOY_KEY"]))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))); !strings.HasPrefix(second, got) {
				t.Errorf("sent the key %s", got)
			}
			var logs string
			_ = conn.QueryRow("SELECT group_concat(logs || steps || config_snapshot) FROM deployments").Scan(&logs)
			if strings.Contains(logs, "PRIVATE") {
				t.Error("the deployment holds the private key")
			}
			return
		case <-time.After(10 * time.Second):
			t.Fatal("no deploy was sent")
		}
	}
}

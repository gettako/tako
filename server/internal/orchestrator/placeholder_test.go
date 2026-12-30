package orchestrator_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func newPlaceholderOrch(t *testing.T) (*orchestrator.Orchestrator, context.Context) {
	t.Helper()
	dbConn, err := store.OpenDB(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { dbConn.Close() })
	if err := storetest.Migrate(dbConn); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(dbConn, events.NewBus(), "test-secret")
	orch.EnablePlaceholderSync()
	ctx := context.Background()
	_, _ = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "n1", Name: "n1", IpAddress: "10.0.0.9"})
	return orch, ctx
}

func addService(t *testing.T, orch *orchestrator.Orchestrator, ctx context.Context, slug, typ string, domains ...string) *db.Service {
	t.Helper()
	srv, err := orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: "p1", NodeID: "n1", Name: slug, Slug: slug, Type: typ,
		Image: "nginx:alpine", Ports: []int32{8080}, Domains: domains,
	})
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

func TestPlaceholderDomainsCoverEveryAttachedDomainExceptTheConsole(t *testing.T) {
	orch, ctx := newPlaceholderOrch(t)
	live := addService(t, orch, ctx, "shop", "app", "shop.example.com")
	stopped := addService(t, orch, ctx, "old", "app", "old.example.com")
	_ = orch.Queries().UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: live.ID, Status: "healthy"})
	_ = orch.Queries().UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: stopped.ID, Status: "stopped"})
	addService(t, orch, ctx, "pg", "database", "db.example.com")
	addService(t, orch, ctx, "tako-ui", "app", "console.example.com")
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{Key: "domain_settings", Value: `{"domain":"console.example.com"}`})

	got, err := orch.PlaceholderSync(ctx, "n1")
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(got.Domains)
	joined := strings.Join(got.Domains, ",")
	for _, want := range []string{"shop.example.com", "old.example.com"} {
		if !strings.Contains(joined, want) {
			t.Errorf("%s missing from %s", want, joined)
		}
	}
	for _, not := range []string{"console.example.com", "db.example.com"} {
		if strings.Contains(joined, not) {
			t.Errorf("%s must not be given a placeholder: %s", not, joined)
		}
	}
	if !got.Branding {
		t.Error("branding is on unless the operator turns it off")
	}
	// The stopped service's domain is reported as stopped; the healthy one's is not.
	stoppedSet := strings.Join(got.Stopped, ",")
	if !strings.Contains(stoppedSet, "old.example.com") || strings.Contains(stoppedSet, "shop.example.com") {
		t.Errorf("stopped = %v", got.Stopped)
	}
}

func TestAFirstDeploymentIsNamedWhileItRuns(t *testing.T) {
	orch, ctx := newPlaceholderOrch(t)
	srv := addService(t, orch, ctx, "shop", "app", "shop.example.com")
	deploying := func() string {
		got, err := orch.PlaceholderSync(ctx, "n1")
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(got.Deploying, ",")
	}
	if got := deploying(); got != "" {
		t.Errorf("before: %s", got)
	}
	if _, err := orch.Queries().CreateDeployment(ctx, db.CreateDeploymentParams{ID: "dep-1", ServiceID: srv.ID, Status: "building", Steps: "[]"}); err != nil {
		t.Fatal(err)
	}
	if got := deploying(); !strings.Contains(got, "shop.example.com") {
		t.Errorf("while it runs: %q", got)
	}
	// A later deployment keeps the old version online, or replaces one that failed.
	_ = orch.Queries().UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: srv.ID, Status: "error"})
	if got := deploying(); got != "" {
		t.Errorf("after: %s", got)
	}
}

func TestPlaceholderBrandingFollowsPlatformSettings(t *testing.T) {
	orch, ctx := newPlaceholderOrch(t)
	_, _ = orch.Queries().SetSetting(ctx, db.SetSettingParams{Key: "platform_settings", Value: `{"placeholderBranding":false}`})
	got, err := orch.PlaceholderSync(ctx, "n1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Branding {
		t.Error("placeholderBranding:false must turn the credit off")
	}
}

func TestPlaceholderSyncIsSentWithTheLatestStateAndNeverStale(t *testing.T) {
	orch, ctx := newPlaceholderOrch(t)
	taskChan := make(chan *takov1.MasterTask, 8)
	sess := orch.RegisterAgentSession("n1", taskChan)
	defer orch.UnregisterAgentSession("n1")

	got := make(chan string, 8)
	go func() {
		for task := range taskChan {
			if ca := task.GetContainerAction(); ca != nil {
				got <- ca.GetAction()
				sess.HandleResult(&takov1.AgentTaskResult{
					TaskId: task.GetTaskId(),
					Result: &takov1.AgentTaskResult_ContainerActionResult{ContainerActionResult: &takov1.ContainerActionResponse{Success: true}},
				})
			}
		}
	}()

	srv := addService(t, orch, ctx, "shop", "app", "shop.example.com")
	orch.RequestPlaceholderSync("n1")
	orch.RequestPlaceholderSync("n1")
	// The service is deleted before the second request is computed: the last message sent must
	// not carry its domain.
	_ = orch.Queries().DeleteService(ctx, srv.ID)
	orch.RequestPlaceholderSync("n1")

	var last string
	deadline := time.After(3 * time.Second)
	for settled := false; !settled; {
		select {
		case a := <-got:
			last = a
		case <-time.After(300 * time.Millisecond):
			settled = last != ""
		case <-deadline:
			t.Fatal("no placeholder sync was sent")
		}
	}
	if !strings.HasPrefix(last, "sync-placeholders:") {
		t.Fatalf("action = %q", last)
	}
	var payload struct {
		Domains []string `json:"domains"`
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(last, "sync-placeholders:")), &payload); err != nil {
		t.Fatal(err)
	}
	for _, d := range payload.Domains {
		if strings.Contains(d, "shop.example.com") {
			t.Fatalf("stale domain in the last sync: %v", payload.Domains)
		}
	}
}

func TestRequestPlaceholderSyncWithoutAnAgentDoesNothingBad(t *testing.T) {
	orch, _ := newPlaceholderOrch(t)
	orch.RequestPlaceholderSync("n1") // no session registered: must return, not block or panic
}

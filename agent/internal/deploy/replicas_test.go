package deploy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
)

func TestExecutorMultiReplicaDeployAndTraefikLoadBalancer(t *testing.T) {
	fake := newFakeDockerEngine()
	fake.inspectFn = func(_ string, _ int) (types.ContainerJSON, error) {
		return types.ContainerJSON{
			ContainerJSONBase: &types.ContainerJSONBase{
				State: &types.ContainerState{Running: true},
			},
		}, nil
	}

	exec := &Executor{
		dockerCli:            fake,
		probeInterval:        1 * time.Millisecond,
		traefikConvergeDelay: 0,
	}

	dynamicDir := t.TempDir()
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dynamicDir)

	req := &takov1.DeployRequest{
		DeploymentId:  "dep-rep-1",
		ServiceId:     "srv-api",
		ServiceName:   "api",
		Image:         "nginx:alpine",
		CommitHash:    "11223344",
		Ports:         []int32{8080},
		Domains:       []string{"api.example.com"},
		PublishToHost: true,
		EnvVars: map[string]string{
			"_TAKO_REPLICAS":         "3",
			"TAKO_PREVIEW_RETENTION": "1",
		},
	}

	if err := exec.ExecuteDeployWithCallback(context.Background(), req, nil); err != nil {
		t.Fatalf("ExecuteDeployWithCallback failed: %v", err)
	}

	// Verify 3 containers created with -r0, -r1, -r2 names
	wantNames := []string{
		"tako-app-api-11223344-r0",
		"tako-app-api-11223344-r1",
		"tako-app-api-11223344-r2",
	}
	if len(fake.createdNames) != 3 {
		t.Fatalf("expected 3 created replica containers, got %d: %v", len(fake.createdNames), fake.createdNames)
	}
	for i, want := range wantNames {
		if fake.createdNames[i] != want {
			t.Errorf("replica[%d] name = %q, want %q", i, fake.createdNames[i], want)
		}
	}

	// Static host port binding must ONLY be attached to replica 0 so replicas 1..2 never collide
	if len(fake.createdHosts[0].PortBindings) == 0 {
		t.Errorf("expected replica 0 to have host PortBindings when publishToHost=true")
	}
	if len(fake.createdHosts[1].PortBindings) != 0 || len(fake.createdHosts[2].PortBindings) != 0 {
		t.Errorf("expected replicas 1..2 to have no conflicting host PortBindings, got r1=%+v r2=%+v",
			fake.createdHosts[1].PortBindings, fake.createdHosts[2].PortBindings)
	}

	// Verify canonical Traefik YAML lists all 3 replica servers
	ymlBytes, err := os.ReadFile(filepath.Join(dynamicDir, "api.yml"))
	if err != nil {
		t.Fatalf("expected canonical api.yml: %v", err)
	}
	yml := string(ymlBytes)
	for _, name := range wantNames {
		wantURL := `url: "http://` + name + `:8080"`
		if !strings.Contains(yml, wantURL) {
			t.Errorf("expected api.yml to contain %s, got:\n%s", wantURL, yml)
		}
	}
}

func TestPruneOldDeployments_GroupsReplicaDeployments(t *testing.T) {
	fake := newFakeDockerEngine()
	now := time.Now().Unix()
	// 2 deployments x 3 replicas each = 6 containers; retentionLimit = 1 deployment -> keep all 3 new replicas, prune all 3 old replicas!
	fake.containers = []types.Container{
		{ID: "new-r0", Names: []string{"/tako-app-api-22222222-r0"}, Created: now, Labels: map[string]string{"tako.service.id": "srv-api", "tako.commit.prefix": "22222222"}},
		{ID: "new-r1", Names: []string{"/tako-app-api-22222222-r1"}, Created: now, Labels: map[string]string{"tako.service.id": "srv-api", "tako.commit.prefix": "22222222"}},
		{ID: "new-r2", Names: []string{"/tako-app-api-22222222-r2"}, Created: now, Labels: map[string]string{"tako.service.id": "srv-api", "tako.commit.prefix": "22222222"}},
		{ID: "old-r0", Names: []string{"/tako-app-api-11111111-r0"}, Created: now - 60, Labels: map[string]string{"tako.service.id": "srv-api", "tako.commit.prefix": "11111111"}},
		{ID: "old-r1", Names: []string{"/tako-app-api-11111111-r1"}, Created: now - 60, Labels: map[string]string{"tako.service.id": "srv-api", "tako.commit.prefix": "11111111"}},
		{ID: "old-r2", Names: []string{"/tako-app-api-11111111-r2"}, Created: now - 60, Labels: map[string]string{"tako.service.id": "srv-api", "tako.commit.prefix": "11111111"}},
	}

	exec := &Executor{dockerCli: fake}
	exec.pruneOldDeployments(context.Background(), &takov1.DeployRequest{
		ServiceId:   "srv-api",
		ServiceName: "api",
		EnvVars:     map[string]string{"TAKO_PREVIEW_RETENTION": "1"},
	}, "", t.TempDir(), func(_, _ string, _ bool) {})

	removedSet := make(map[string]bool)
	for _, id := range fake.removedIDs {
		removedSet[id] = true
	}
	for _, kept := range []string{"new-r0", "new-r1", "new-r2"} {
		if removedSet[kept] {
			t.Errorf("expected newest replica %s to be kept, but it was pruned", kept)
		}
	}
	for _, old := range []string{"old-r0", "old-r1", "old-r2"} {
		if !removedSet[old] {
			t.Errorf("expected old replica %s to be pruned, removed=%v", old, fake.removedIDs)
		}
	}
}

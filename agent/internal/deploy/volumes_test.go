package deploy

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
)

func TestExecutorAppliesNamedVolumesAndReadOnlyBindMounts(t *testing.T) {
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

	volsJSON, _ := json.Marshal([]map[string]any{
		{"type": "volume", "source": "vaultwarden-data", "target": "/data", "readOnly": false},
		{"type": "bind", "source": "/etc/localtime", "target": "/etc/localtime", "readOnly": true},
	})

	req := &takov1.DeployRequest{
		DeploymentId: "dep-vw-1",
		ServiceId:    "srv-vw",
		ServiceName:  "vaultwarden",
		Image:        "vaultwarden/server:latest",
		CommitHash:   "11112222",
		Ports:        []int32{80},
		Domains:      []string{"vault.example.com"},
		EnvVars: map[string]string{
			"_TAKO_VOLUMES": string(volsJSON),
			"DOMAIN":        "https://vault.example.com",
		},
	}

	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())

	if err := exec.ExecuteDeployWithCallback(context.Background(), req, nil); err != nil {
		t.Fatalf("ExecuteDeployWithCallback failed: %v", err)
	}

	if len(fake.createdHosts) != 1 {
		t.Fatalf("expected 1 created container, got %d", len(fake.createdHosts))
	}

	binds := fake.createdHosts[0].Binds
	want := []string{"vaultwarden-data:/data", "/etc/localtime:/etc/localtime:ro"}
	if len(binds) != len(want) {
		t.Fatalf("expected binds %v, got %v", want, binds)
	}
	for i := range want {
		if binds[i] != want[i] {
			t.Errorf("bind[%d] = %q, want %q", i, binds[i], want[i])
		}
	}

	// Ensure _TAKO_VOLUMES was stripped from container Env
	for _, kv := range fake.createdConfigs[0].Env {
		if kv == "_TAKO_VOLUMES="+string(volsJSON) {
			t.Errorf("_TAKO_VOLUMES leaked into container env")
		}
	}
}

func TestExecutorDeduplicatesExplicitDBVolumeMount(t *testing.T) {
	volsJSON, _ := json.Marshal([]map[string]any{
		{"type": "volume", "source": "custom-pg-data", "target": "/var/lib/postgresql/data", "readOnly": false},
		{"type": "bind", "source": "/srv/pg-init", "target": "/docker-entrypoint-initdb.d", "readOnly": true},
	})

	binds := buildContainerBinds("mydb", "postgres:16-alpine", map[string]string{
		"_TAKO_VOLUMES": string(volsJSON),
	}, "", nil)

	if len(binds) != 2 {
		t.Fatalf("expected exactly 2 binds (auto postgres volume deduplicated), got %v", binds)
	}
	if binds[0] != "custom-pg-data:/var/lib/postgresql/data" || binds[1] != "/srv/pg-init:/docker-entrypoint-initdb.d:ro" {
		t.Fatalf("unexpected binds: %v", binds)
	}
}

package deploy

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/go-connections/nat"
)

func TestExecutorMultiPortTCPAndUDPWithTraefikHTTP(t *testing.T) {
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

	pmJSON, _ := json.Marshal([]map[string]any{
		{"hostPort": 53, "containerPort": 53, "protocol": "udp", "hostIp": "0.0.0.0"},
		{"hostPort": 53, "containerPort": 53, "protocol": "tcp", "hostIp": "0.0.0.0"},
		{"hostPort": 853, "containerPort": 853, "protocol": "tcp", "hostIp": "127.0.0.1"},
	})

	dynamicDir := t.TempDir()
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dynamicDir)

	req := &takov1.DeployRequest{
		DeploymentId: "dep-ag-1",
		ServiceId:    "srv-adguard",
		ServiceName:  "adguard",
		Image:        "adguard/adguardhome:latest",
		CommitHash:   "aabbccdd",
		Ports:        []int32{3000},
		Domains:      []string{"dns.example.com"},
		EnvVars: map[string]string{
			"_TAKO_PORT_MAPPINGS": string(pmJSON),
		},
	}

	if err := exec.ExecuteDeployWithCallback(context.Background(), req, nil); err != nil {
		t.Fatalf("ExecuteDeployWithCallback failed: %v", err)
	}

	if len(fake.createdConfigs) != 1 || len(fake.createdHosts) != 1 {
		t.Fatalf("expected 1 created container, got %d", len(fake.createdConfigs))
	}

	exposed := fake.createdConfigs[0].ExposedPorts
	bindings := fake.createdHosts[0].PortBindings

	checks := []struct {
		port   nat.Port
		hostIP string
		hostP  string
	}{
		{"53/udp", "0.0.0.0", "53"},
		{"53/tcp", "0.0.0.0", "53"},
		{"853/tcp", "127.0.0.1", "853"},
	}

	for _, c := range checks {
		if _, ok := exposed[c.port]; !ok {
			t.Errorf("expected ExposedPorts to contain %s, got %+v", c.port, exposed)
		}
		pb, ok := bindings[c.port]
		if !ok || len(pb) == 0 {
			t.Errorf("expected PortBindings to contain %s, got %+v", c.port, bindings)
			continue
		}
		if pb[0].HostIP != c.hostIP || pb[0].HostPort != c.hostP {
			t.Errorf("PortBindings[%s] = %+v, want HostIP=%s HostPort=%s", c.port, pb[0], c.hostIP, c.hostP)
		}
	}

	// Verify Traefik dynamic config was ALSO written for HTTP port 3000
	ymlBytes, err := os.ReadFile(filepath.Join(dynamicDir, "adguard.yml"))
	if err != nil {
		t.Fatalf("expected Traefik dynamic config adguard.yml: %v", err)
	}
	if !strings.Contains(string(ymlBytes), "dns.example.com") || !strings.Contains(string(ymlBytes), ":3000") {
		t.Errorf("expected Traefik route for dns.example.com -> :3000, got:\n%s", string(ymlBytes))
	}
}

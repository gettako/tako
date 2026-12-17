package deploy

import (
	"context"
	"errors"
	"strings"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// Issue #37: one busy host port must not cancel the other published ports.
func TestDeployPortConflictKeepsOtherMappings(t *testing.T) {
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	eng := newFakeDockerEngine()
	eng.startErrSeq = []error{errors.New("driver failed programming external connectivity: Bind for 0.0.0.0:3000 failed: port is already allocated"), nil}

	req := &takov1.DeployRequest{
		DeploymentId: "dep-abc123456789", ServiceId: "srv-1", ServiceName: "adguard", CommitHash: "deadbeef1234",
		Image: "adguard/adguardhome:latest", Ports: []int32{3000}, PublishToHost: true,
		EnvVars: map[string]string{"_TAKO_PORT_MAPPINGS": `[{"hostPort":53,"containerPort":53,"protocol":"tcp"},{"hostPort":53,"containerPort":53,"protocol":"udp"},{"hostPort":853,"containerPort":853,"protocol":"tcp"}]`},
	}
	var logs []string
	if err := newTestExecutor(eng).ExecuteDeployWithCallback(context.Background(), req, func(c *takov1.DeployLogChunk) {
		logs = append(logs, c.GetMessage())
	}); err != nil {
		t.Fatalf("deploy failed: %v", err)
	}

	if len(eng.createdHosts) != 2 {
		t.Fatalf("expected a create and one retry, got %d creates", len(eng.createdHosts))
	}
	retry := eng.createdHosts[1].PortBindings
	if countBindings(retry) != 3 {
		t.Fatalf("retry must keep the 3 explicit mappings, got %v", retry)
	}
	for _, bs := range retry {
		for _, b := range bs {
			if b.HostPort == "3000" {
				t.Fatalf("conflicting port 3000 must be dropped, got %v", retry)
			}
		}
	}
	if joined := strings.Join(logs, "\n"); !strings.Contains(joined, "3000") || !strings.Contains(joined, "keeping 3 other") {
		t.Errorf("log must say which binding was dropped:\n%s", joined)
	}
}

func TestDropConflictingBindingUnparseableDropsAllAndSaysSo(t *testing.T) {
	_, m, _, _ := buildContainerPorts("x", map[string]string{"_TAKO_PORT_MAPPINGS": `[{"hostPort":53,"containerPort":53}]`}, 0, false)
	out, dropped := dropConflictingBinding(m, "port is already allocated")
	if len(out) != 0 || len(dropped) != 1 {
		t.Fatalf("got out=%v dropped=%v", out, dropped)
	}
}

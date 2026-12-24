package docker

import (
	"slices"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/go-connections/nat"
)

func inspectOf(restarts int, st container.State) types.ContainerJSON {
	return types.ContainerJSON{
		ContainerJSONBase: &types.ContainerJSONBase{RestartCount: restarts, State: &st},
	}
}

func TestApplyRuntimeReportsTheLastExit(t *testing.T) {
	got := &takov1.ContainerTelemetry{}
	applyRuntime(got, inspectOf(4, container.State{
		StartedAt: "2026-12-21T10:00:05Z", FinishedAt: "2026-12-21T10:00:00Z", ExitCode: 137, OOMKilled: true,
	}))
	if got.RestartCount != 4 || got.ExitCode != 137 || !got.OomKilled ||
		got.StartedAt != "2026-12-21T10:00:05Z" || got.FinishedAt != "2026-12-21T10:00:00Z" {
		t.Fatalf("unexpected telemetry: %+v", got)
	}
}

// Exit 137 is a plain SIGKILL unless Docker also says the kernel ran out of memory.
func TestApplyRuntimeDoesNotInferOOMFromExit137(t *testing.T) {
	got := &takov1.ContainerTelemetry{}
	applyRuntime(got, inspectOf(1, container.State{FinishedAt: "2026-12-21T10:00:00Z", ExitCode: 137}))
	if got.ExitCode != 137 || got.OomKilled {
		t.Fatalf("exit 137 without OOMKilled must not be flagged: %+v", got)
	}
}

// A container that never exited has Docker's zero finish time and exit code 0: that is not a clean exit.
func TestApplyRuntimeLeavesExitEmptyForAContainerThatNeverExited(t *testing.T) {
	got := &takov1.ContainerTelemetry{}
	applyRuntime(got, inspectOf(0, container.State{
		StartedAt: "2026-12-21T10:00:05Z", FinishedAt: "0001-01-01T00:00:00Z", Running: true,
	}))
	if got.FinishedAt != "" || got.ExitCode != 0 || got.OomKilled || got.StartedAt == "" {
		t.Fatalf("unexpected telemetry: %+v", got)
	}
}

func TestApplyRuntimeReportsWhereTheContainerIsReached(t *testing.T) {
	ins := inspectOf(0, container.State{})
	ins.NetworkSettings = &types.NetworkSettings{Networks: map[string]*network.EndpointSettings{"tako-network": {Aliases: []string{"tako-app-db"}}}}
	ins.NetworkSettings.Ports = nat.PortMap{"5432/tcp": {{HostIP: "127.0.0.1", HostPort: "5432"}}, "9000/tcp": nil}
	got := &takov1.ContainerTelemetry{ServiceSlug: "db"}
	applyRuntime(got, ins)
	if got.StableHost != "tako-app-db" || !slices.Equal(got.PublishedPorts, []string{"127.0.0.1:5432->5432/tcp"}) {
		t.Fatalf("unexpected telemetry: %+v", got)
	}
	// The container of an older version has no stable name.
	got = &takov1.ContainerTelemetry{ServiceSlug: "db"}
	ins.NetworkSettings.Networks["tako-network"].Aliases = []string{"0123456789ab"}
	if applyRuntime(got, ins); got.StableHost != "" {
		t.Fatalf("stable host %q", got.StableHost)
	}
}

// #401: the console offers these as the target of a domain.
func TestApplyRuntimeReportsTheComposeServiceAndItsPorts(t *testing.T) {
	ins := inspectOf(0, container.State{})
	ins.Config = &container.Config{
		Labels:       map[string]string{"com.docker.compose.project": "tako-app-league", "com.docker.compose.service": "app"},
		ExposedPorts: nat.PortSet{"8000/tcp": {}, "80/tcp": {}, "443/udp": {}},
	}
	got := &takov1.ContainerTelemetry{}
	applyRuntime(got, ins)
	if got.ComposeService != "app" || !slices.Equal(got.ExposedPorts, []int32{80, 8000}) {
		t.Fatalf("unexpected telemetry: %+v", got)
	}
	ins.Config.Labels["com.docker.compose.project"] = "someone-else"
	got = &takov1.ContainerTelemetry{}
	if applyRuntime(got, ins); got.ComposeService != "" || got.ExposedPorts != nil {
		t.Fatalf("a container outside Tako was reported: %+v", got)
	}
}

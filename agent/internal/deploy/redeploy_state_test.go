package deploy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/go-connections/nat"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

type hostContainer struct {
	id, name string
	cfg      *container.Config
	host     *container.HostConfig
	running  bool
}

// fakeHost keeps the state of its containers, unlike fakeDockerEngine. A host port has one holder,
// and a container is unhealthy while another one has the same writable mount, as with a locked file.
type fakeHost struct {
	*fakeDockerEngine
	all        []*hostContainer
	badImage   string // never healthy
	sideBySide bool   // two containers of the service ran at once
	onInspect  func(name string)
}

func (h *fakeHost) find(ref string) *hostContainer {
	for _, c := range h.all {
		if c.id == ref || c.name == ref {
			return c
		}
	}
	return nil
}

func (h *fakeHost) running() (out []*hostContainer) {
	for _, c := range h.all {
		if c.running {
			out = append(out, c)
		}
	}
	return out
}

func (h *fakeHost) ListContainers(_ context.Context, all bool) ([]types.Container, error) {
	var out []types.Container
	for _, c := range h.all {
		if !all && !c.running {
			continue
		}
		tc := types.Container{ID: c.id, Names: []string{"/" + c.name}, Labels: c.cfg.Labels}
		for port, bs := range c.host.PortBindings {
			for _, b := range bs {
				public, _ := nat.ParsePort(b.HostPort)
				tc.Ports = append(tc.Ports, types.Port{PublicPort: uint16(public), PrivatePort: uint16(port.Int()), Type: port.Proto()})
			}
		}
		out = append(out, tc)
	}
	return out, nil
}

func (h *fakeHost) ContainerStop(_ context.Context, ref string, _ container.StopOptions) error {
	if c := h.find(ref); c != nil {
		c.running = false
	}
	return nil
}

func (h *fakeHost) ContainerRemove(_ context.Context, ref string, _ container.RemoveOptions) error {
	h.all = slices.DeleteFunc(h.all, func(c *hostContainer) bool { return c.id == ref || c.name == ref })
	return nil
}

func (h *fakeHost) ContainerCreate(_ context.Context, cfg *container.Config, host *container.HostConfig, _ *network.NetworkingConfig, _ *ocispec.Platform, name string) (container.CreateResponse, error) {
	if h.find(name) != nil {
		return container.CreateResponse{}, fmt.Errorf("the container name %q is already in use", name)
	}
	h.nextContainerSeq++
	c := &hostContainer{id: fmt.Sprintf("ctr%012d", h.nextContainerSeq), name: name, cfg: cfg, host: host}
	h.all = append(h.all, c)
	return container.CreateResponse{ID: c.id}, nil
}

func (h *fakeHost) ContainerStart(_ context.Context, ref string, _ container.StartOptions) error {
	c := h.find(ref)
	if c == nil {
		return errors.New("no such container")
	}
	for _, other := range h.running() {
		for port, bs := range c.host.PortBindings {
			for _, b := range bs {
				if slices.ContainsFunc(other.host.PortBindings[port], func(o nat.PortBinding) bool { return o.HostPort == b.HostPort }) {
					return fmt.Errorf("Bind for 0.0.0.0:%s failed: port is already allocated", b.HostPort)
				}
			}
		}
		h.sideBySide = h.sideBySide || other != c
	}
	c.running = true
	return nil
}

func (h *fakeHost) ContainerInspect(_ context.Context, ref string) (types.ContainerJSON, error) {
	c := h.find(ref)
	if c == nil {
		return types.ContainerJSON{}, errors.New("no such container")
	}
	if h.onInspect != nil {
		h.onInspect(c.name)
	}
	status := "healthy"
	if c.cfg.Image == h.badImage {
		status = "unhealthy"
	}
	for _, other := range h.running() {
		for _, b := range c.host.Binds {
			if other != c && !strings.HasSuffix(b, ":ro") && slices.Contains(other.host.Binds, b) {
				status = "unhealthy"
			}
		}
	}
	return types.ContainerJSON{
		ContainerJSONBase: &types.ContainerJSONBase{ID: c.id, Image: c.cfg.Image, HostConfig: c.host,
			State: &types.ContainerState{Running: c.running, Health: &types.Health{Status: status}}},
		Config: c.cfg,
	}, nil
}

const dnsPorts = `[{"hostPort":53,"containerPort":53,"protocol":"tcp"},{"hostPort":53,"containerPort":53,"protocol":"udp"},{"hostPort":853,"containerPort":853,"protocol":"tcp"}]`

func (h *fakeHost) deploy(t *testing.T, depID, image, volumes string) error {
	t.Helper()
	return newTestExecutor(h).ExecuteDeployWithCallback(context.Background(), &takov1.DeployRequest{
		DeploymentId: depID, ServiceId: "srv-dns", ServiceName: "dns", Image: image, Ports: []int32{3000},
		EnvVars: map[string]string{"_TAKO_PORT_MAPPINGS": dnsPorts, "_TAKO_VOLUMES": volumes},
	}, nil)
}

// Issue #408: the new container waited for a file that the old one still had locked.
func TestRedeployNeverRunsTwoContainersOnTheSameWritableMount(t *testing.T) {
	for name, c := range map[string]struct {
		volumes    string
		sideBySide bool
	}{
		"bind mount":   {volumes: `[{"type":"bind","source":"/opt/dns/work","target":"/work"}]`},
		"named volume": {volumes: `[{"type":"volume","source":"dns-work","target":"/work"}]`},
		"one of two is writable": {
			volumes: `[{"type":"bind","source":"/etc/dns","target":"/conf","readOnly":true},{"type":"bind","source":"/opt/dns/work","target":"/work"}]`,
		},
		"read-only": {volumes: `[{"type":"bind","source":"/etc/dns","target":"/conf","readOnly":true}]`, sideBySide: true},
		"no mount":  {volumes: "[]", sideBySide: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
			h := &fakeHost{fakeDockerEngine: newFakeDockerEngine()}
			for _, dep := range []string{"dep-11111111", "dep-22222222", "dep-33333333"} {
				if err := h.deploy(t, dep, "dns:1", c.volumes); err != nil {
					t.Fatalf("%s: %v", dep, err)
				}
			}
			if h.sideBySide != c.sideBySide {
				t.Errorf("two containers ran at once = %v, want %v", h.sideBySide, c.sideBySide)
			}
			if live := h.find("tako-app-dns-33333333"); live == nil || !live.running || countBindings(live.host.PortBindings) != 3 {
				t.Errorf("the new container does not run with its 3 ports: %+v", live)
			}
		})
	}
}

// Issue #408: a deploy takes the host ports from the running container, and when it failed, that
// container stayed up without them.
func TestFailedDeployLeavesThePreviousContainerWithItsHostPorts(t *testing.T) {
	for name, volumes := range map[string]string{
		"bind mount": `[{"type":"bind","source":"/opt/dns/work","target":"/work"}]`,
		"no mount":   "[]",
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
			h := &fakeHost{fakeDockerEngine: newFakeDockerEngine(), badImage: "dns:2"}
			if err := h.deploy(t, "dep-11111111", "dns:1", volumes); err != nil {
				t.Fatal(err)
			}
			// The redeploy, and then a rollback that fails as well.
			for _, dep := range []string{"dep-22222222", "dep-33333333"} {
				if err := h.deploy(t, dep, "dns:2", volumes); err == nil {
					t.Fatalf("%s succeeded", dep)
				}
				up := h.running()
				if len(up) != 1 || up[0].name != "tako-app-dns-11111111" {
					t.Fatalf("after %s: %d containers run", dep, len(up))
				}
				if got := up[0].host.PortBindings; countBindings(got) != 3 {
					t.Errorf("after %s: port bindings = %v, want 53/tcp, 53/udp and 853/tcp", dep, got)
				}
			}
		})
	}
}

// A cancelled redeploy of a revision keeps the replacement, which has the host ports by then. Taking
// them back would leave the other container, which may be the live one, unable to start.
func TestCancelledRedeployLeavesBothContainersRunning(t *testing.T) {
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	h := &fakeHost{fakeDockerEngine: newFakeDockerEngine()}
	for _, dep := range []string{"dep-11111111", "dep-22222222"} {
		if err := h.deploy(t, dep, "dns:1", "[]"); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.onInspect = func(name string) {
		if name == "tako-app-dns-11111111" {
			cancel()
		}
	}
	err := newTestExecutor(h).ExecuteDeployWithCallback(ctx, &takov1.DeployRequest{
		DeploymentId: "dep-11111111", ServiceId: "srv-dns", ServiceName: "dns", Image: "dns:1", Ports: []int32{3000},
		EnvVars: map[string]string{"_TAKO_PORT_MAPPINGS": dnsPorts},
	}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if up := h.running(); len(up) != 2 {
		t.Errorf("%d containers run, want 2", len(up))
	}
}

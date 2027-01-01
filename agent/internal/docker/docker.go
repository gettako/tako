// Package docker provides a wrapper around the Docker Engine API SDK for container
// lifecycle operations, telemetry metrics sampling, and log streaming.
package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/events"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/client"
	"github.com/docker/docker/pkg/stdcopy"

	"gettako.dev/tako/agent/internal/fugu"
	"gettako.dev/tako/agent/internal/traefik"
)

// containerMetricSample holds timestamped metric counters used to compute rate deltas (CPU, Network Rx/Tx).
type containerMetricSample struct {
	recordedAt time.Time
	cpuTotal   uint64
	rxBytes    uint64
	txBytes    uint64
}

// Client wraps the official Docker engine client with Tako-specific helper methods
// for container resolution, resource telemetry polling, and safe reboot triggers.
type Client struct {
	cli               *client.Client
	prevMetricsMu     sync.Mutex
	prevMetrics       map[string]containerMetricSample
	cachedTelemetryMu sync.RWMutex
	cachedTelemetry   []*takov1.ContainerTelemetry
	host              hostAddresses
}

// New creates a Docker engine client connected via environment or local socket.
func New() (*Client, error) {
	cli, err := client.NewClientWithOpts(
		client.FromEnv,
		client.WithAPIVersionNegotiation(),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create docker client: %w", err)
	}

	return &Client{
		cli:         cli,
		prevMetrics: make(map[string]containerMetricSample),
	}, nil
}

// Version returns the Docker engine version string.
func (c *Client) Version(ctx context.Context) (string, error) {
	v, err := c.cli.ServerVersion(ctx)
	if err != nil {
		return "unknown", err
	}
	return v.Version, nil
}

// ListContainers returns all active and stopped containers.
func (c *Client) ListContainers(ctx context.Context, all bool) ([]types.Container, error) {
	return c.cli.ContainerList(ctx, container.ListOptions{All: all})
}

// Events returns a channel of container-related Docker events and an error channel.
func (c *Client) Events(ctx context.Context) (<-chan events.Message, <-chan error) {
	eventFilter := filters.NewArgs()
	eventFilter.Add("type", "container")

	return c.cli.Events(ctx, events.ListOptions{
		Filters: eventFilter,
	})
}

// isTakoSystemContainer reports whether name is one of Tako's own platform infrastructure
// containers (such as the Traefik ingress proxy).
func isTakoSystemContainer(name string) bool {
	switch name = strings.TrimPrefix(name, "/"); name {
	case "tako-traefik", "tako-server", "tako-console", "tako-agent":
		return true
	default:
		return fugu.Owns(name)
	}
}

// isTakoManagedContainer reports whether a container was created by Tako
// based on its Tako service labels, canonical "tako-app-" prefix, or platform system name.
func isTakoManagedContainer(name string, labels map[string]string) bool {
	if isTakoSystemContainer(name) {
		return true
	}
	if labels != nil {
		if labels["tako.service.id"] != "" || labels["tako.service.name"] != "" {
			return true
		}
	}
	return strings.HasPrefix(strings.TrimPrefix(name, "/"), "tako-app-")
}

// ResolveContainer resolves a container name or service identifier to an active Tako-managed Docker
// container name/ID. Direct inspect matches are only accepted for Tako-managed containers so
// foreign containers sharing a bare service slug are never touched.
func (c *Client) ResolveContainer(ctx context.Context, containerName string) string {
	if c.cli == nil || containerName == "" {
		return containerName
	}

	// Direct inspect check — only accept containers managed by Tako.
	if info, err := c.cli.ContainerInspect(ctx, containerName); err == nil {
		var labels map[string]string
		if info.Config != nil {
			labels = info.Config.Labels
		}
		if isTakoManagedContainer(info.Name, labels) {
			return containerName
		}
	}

	clean := strings.TrimPrefix(containerName, "/")
	if isTakoSystemContainer(clean) {
		return clean
	}

	// Query matching Tako containers
	containers := c.ResolveAllContainers(ctx, containerName)
	if len(containers) > 0 {
		return containers[0]
	}

	if strings.HasPrefix(clean, "tako-app-") {
		return containerName
	}
	return "tako-app-" + clean
}

// ComposeTargetPrefix marks a container reference of the form compose:<slug>/<service>.
// The server sends it for a service of a Compose stack, because the real container name
// depends on the stack (tako-app-<slug>-<service>-1, or a custom container_name).
const ComposeTargetPrefix = "compose:"

// ParseComposeTarget splits compose:<slug>/<service> into the Compose project and service name.
func ParseComposeTarget(ref string) (project, service string, ok bool) {
	rest, found := strings.CutPrefix(ref, ComposeTargetPrefix)
	if !found {
		return "", "", false
	}
	slug, service, found := strings.Cut(rest, "/")
	slug = traefik.SanitizeName(slug)
	if !found || slug == "" || service == "" {
		return "", "", false
	}
	return "tako-app-" + slug, service, true
}

// resolveComposeTarget turns a compose:<slug>/<service> reference into the name of a running
// container of that service. ok is false when ref is not a Compose reference.
func (c *Client) resolveComposeTarget(ctx context.Context, ref string) (name string, ok bool, err error) {
	project, service, ok := ParseComposeTarget(ref)
	if !ok {
		return ref, false, nil
	}
	names := c.ResolveComposeService(ctx, project, service)
	if len(names) == 0 {
		return "", true, fmt.Errorf("compose service %q has no running container", service)
	}
	return names[0], true, nil
}

// resolveTarget resolves the container an exec or logs request is aimed at: a compose:<slug>/<service>
// reference goes through the Compose labels, anything else through ResolveContainer.
func (c *Client) resolveTarget(ctx context.Context, containerName string) (string, error) {
	if name, ok, err := c.resolveComposeTarget(ctx, containerName); ok {
		return name, err
	}
	return c.ResolveContainer(ctx, containerName), nil
}

// ResolveComposeService returns the names of running containers of one service of a Compose
// project, found through the labels Docker Compose sets on them.
func (c *Client) ResolveComposeService(ctx context.Context, project, service string) []string {
	all, err := c.ListContainers(ctx, false)
	if err != nil {
		return nil
	}
	return ComposeServiceContainers(all, project, service)
}

// ComposeServiceContainers filters containers down to one service of a Compose project.
func ComposeServiceContainers(all []types.Container, project, service string) []string {
	var names []string
	for _, cont := range all {
		if cont.Labels["com.docker.compose.project"] == project && cont.Labels["com.docker.compose.service"] == service && len(cont.Names) > 0 {
			names = append(names, strings.TrimPrefix(cont.Names[0], "/"))
		}
	}
	return names
}

// OwnedByOther reports whether a container's labels name a service other than slug. Names alone do
// not tell: tako-app-web-api-1a2b3c4d also starts like a container of the service "web". slug may
// carry a revision, as in web-1a2b3c4d.
func OwnedByOther(cont types.Container, slug string) bool {
	owner := cont.Labels["tako.service.name"]
	if project, ok := strings.CutPrefix(cont.Labels["com.docker.compose.project"], "tako-app-"); ok && owner == "" {
		owner = project
	}
	return owner != "" && owner != slug && !strings.HasPrefix(slug, owner+"-")
}

// ResolveAllContainers returns all Tako-managed container names/IDs matching the given identifier
// or service slug, prioritizing running containers and sorting by newest created timestamp first.
// Foreign containers that happen to share the bare slug are never matched.
func (c *Client) ResolveAllContainers(ctx context.Context, nameOrSlug string) []string {
	if c.cli == nil || nameOrSlug == "" {
		if nameOrSlug != "" {
			return []string{nameOrSlug}
		}
		return nil
	}

	all, err := c.cli.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		if strings.HasPrefix(strings.TrimPrefix(nameOrSlug, "/"), "tako-app-") {
			return []string{nameOrSlug}
		}
		return nil
	}

	var result []string
	for _, m := range matchContainers(all, nameOrSlug) {
		result = append(result, containerName(m))
	}
	return result
}

// LiveReplicas returns the running containers of the newest revision of a service, by label: a
// revision has one container per replica. Without a running container it returns the newest one.
func (c *Client) LiveReplicas(ctx context.Context, slug string) []string {
	if c.cli == nil {
		return nil
	}
	all, err := c.ListContainers(ctx, true)
	if err != nil {
		return nil
	}
	return liveReplicas(all, slug)
}

func liveReplicas(all []types.Container, slug string) []string {
	matched := matchContainers(all, slug)
	if len(matched) == 0 {
		return nil
	}
	newest := matched[0]
	names := []string{containerName(newest)}
	revision := newest.Labels["tako.commit.prefix"]
	if revision == "" || newest.State != "running" {
		return names
	}
	for _, m := range matched[1:] {
		if m.State == "running" && m.Labels["tako.commit.prefix"] == revision && m.Labels["tako.service.name"] == newest.Labels["tako.service.name"] {
			names = append(names, containerName(m))
		}
	}
	sort.Strings(names)
	return names
}

func containerName(c types.Container) string {
	if len(c.Names) > 0 {
		return strings.TrimPrefix(c.Names[0], "/")
	}
	return c.ID
}

// matchContainers implements ResolveAllContainers on a container list.
func matchContainers(all []types.Container, nameOrSlug string) []types.Container {
	slug := strings.TrimPrefix(strings.TrimPrefix(nameOrSlug, "/"), "tako-app-")
	prefix := "tako-app-" + slug + "-"
	legacy := "tako-app-" + slug

	var matched []types.Container
	for _, cont := range all {
		isMatch := cont.Labels["tako.service.name"] == slug || cont.Labels["tako.service.id"] == nameOrSlug
		if !isMatch && !OwnedByOther(cont, slug) {
			for _, n := range cont.Names {
				clean := strings.TrimPrefix(n, "/")
				if strings.HasPrefix(clean, prefix) || clean == legacy {
					isMatch = true
					break
				}
			}
		}
		if isMatch {
			matched = append(matched, cont)
		}
	}

	if len(matched) == 0 {
		// Secondary fallback: if nameOrSlug contained a revision suffix (like tako-app-my-slug-d060ee29)
		// but that specific revision container is not present or dead, resolve to active containers for the base service
		baseSlug := slug
		if idx := strings.LastIndex(slug, "-"); idx > 0 && len(slug)-idx-1 >= 7 {
			candidateHash := slug[idx+1:]
			isHex := true
			for _, ch := range candidateHash {
				if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
					isHex = false
					break
				}
			}
			if isHex {
				baseSlug = slug[:idx]
			}
		}

		if baseSlug != slug {
			basePrefix := "tako-app-" + baseSlug + "-"
			baseLegacy := "tako-app-" + baseSlug
			for _, cont := range all {
				isMatch := cont.Labels["tako.service.name"] == baseSlug
				if !isMatch && !OwnedByOther(cont, baseSlug) {
					for _, n := range cont.Names {
						clean := strings.TrimPrefix(n, "/")
						if strings.HasPrefix(clean, basePrefix) || clean == baseLegacy {
							isMatch = true
							break
						}
					}
				}
				if isMatch {
					matched = append(matched, cont)
				}
			}
		}
	}

	if len(matched) == 0 {
		return nil
	}

	// Sort: running containers first, then newest Created timestamp first
	sort.Slice(matched, func(i, j int) bool {
		iRunning := matched[i].State == "running"
		jRunning := matched[j].State == "running"
		if iRunning != jRunning {
			return iRunning
		}
		return matched[i].Created > matched[j].Created
	})
	return matched
}

// Exec runs a command inside a running container and returns stdout/stderr and exit code.
type streamChunkWriter struct {
	onChunk func(chunk string)
}

func (w *streamChunkWriter) Write(p []byte) (n int, err error) {
	if len(p) > 0 && w.onChunk != nil {
		w.onChunk(string(p))
	}
	return len(p), nil
}

// ExecStream executes a command inside a container, streaming stdout/stderr chunks in real time.
func (c *Client) ExecStream(ctx context.Context, containerName string, cmd string, stdin []byte, onChunk func(chunk string)) (int, error) {
	if c.cli == nil {
		return 1, fmt.Errorf("docker client not available")
	}

	target, err := c.resolveTarget(ctx, containerName)
	if err != nil {
		return 1, err
	}

	execCfg := container.ExecOptions{
		AttachStdin:  len(stdin) > 0,
		AttachStdout: true,
		AttachStderr: true,
		Cmd:          []string{"/bin/sh", "-c", cmd},
	}

	execIDResp, err := c.cli.ContainerExecCreate(ctx, target, execCfg)
	if err != nil {
		return 1, fmt.Errorf("failed to create exec: %w", err)
	}

	resp, err := c.cli.ContainerExecAttach(ctx, execIDResp.ID, container.ExecStartOptions{})
	if err != nil {
		return 1, fmt.Errorf("failed to attach exec: %w", err)
	}
	defer resp.Close()

	if len(stdin) > 0 {
		go func() { // a command that prints before it has read everything must not block both sides
			_, _ = resp.Conn.Write(stdin)
			_ = resp.CloseWrite()
		}()
	}
	writer := &streamChunkWriter{onChunk: onChunk}
	_, _ = stdcopy.StdCopy(writer, writer, resp.Reader)

	inspect, err := c.cli.ContainerExecInspect(ctx, execIDResp.ID)
	exitCode := 0
	if err == nil {
		exitCode = inspect.ExitCode
	}

	return exitCode, nil
}

// Exec executes a command inside a container and buffers the full output.
func (c *Client) Exec(ctx context.Context, containerName string, cmd string) (string, int, error) {
	var buf strings.Builder
	code, err := c.ExecStream(ctx, containerName, cmd, nil, func(chunk string) {
		buf.WriteString(chunk)
	})
	return buf.String(), code, err
}

// Logs fetches stdout/stderr output from a container.
func (c *Client) Logs(ctx context.Context, containerName string, tailLines int) (string, error) {
	if c.cli == nil {
		return "", fmt.Errorf("docker client not available")
	}

	target, err := c.resolveTarget(ctx, containerName)
	if project, service, ok := ParseComposeTarget(containerName); ok && err != nil {
		// An exited container still has its log.
		all, _ := c.ListContainers(ctx, true)
		if names := ComposeServiceContainers(all, project, service); len(names) > 0 {
			target, err = names[0], nil
		}
	}
	if err != nil {
		return "", err
	}
	return c.ContainerLogs(ctx, target, tailLines)
}

// ContainerLogs fetches the output of exactly this container, by name or ID.
func (c *Client) ContainerLogs(ctx context.Context, target string, tailLines int) (string, error) {
	info, err := c.cli.ContainerInspect(ctx, target)
	if err != nil {
		return "", err
	}

	tail := "100"
	if tailLines > 0 {
		tail = fmt.Sprintf("%d", tailLines)
	}

	reader, err := c.cli.ContainerLogs(ctx, target, container.LogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Tail:       tail,
		Timestamps: true,
	})
	if err != nil {
		return "", err
	}
	defer reader.Close()

	var outBuf, errBuf bytes.Buffer
	if info.Config != nil && info.Config.Tty {
		// With a TTY, Docker sends the output as it is, without the stream headers.
		_, err = io.Copy(&outBuf, reader)
	} else {
		_, err = stdcopy.StdCopy(&outBuf, &errBuf, reader)
	}
	if err != nil && outBuf.Len()+errBuf.Len() == 0 {
		return "", err
	}

	res := outBuf.String()
	if errBuf.Len() > 0 {
		if res != "" {
			res += "\n" + errBuf.String()
		} else {
			res = errBuf.String()
		}
	}
	return res, nil
}

// ContainerAction performs start, stop, or restart on a container.
func (c *Client) ContainerAction(ctx context.Context, containerName string, action string) error {
	if c.cli == nil {
		return fmt.Errorf("docker client not available")
	}

	if strings.HasPrefix(action, "update-limits:") {
		parts := strings.Split(action, ":")
		if len(parts) >= 4 {
			var cpuCores float64
			var memoryMb, swapMb int64
			_, _ = fmt.Sscanf(parts[1], "%f", &cpuCores)
			_, _ = fmt.Sscanf(parts[2], "%d", &memoryMb)
			_, _ = fmt.Sscanf(parts[3], "%d", &swapMb)

			targets := c.ResolveAllContainers(ctx, containerName)
			if len(targets) == 0 {
				return fmt.Errorf("no running container found for %s", containerName)
			}
			var lastErr error
			for _, t := range targets {
				var resources container.Resources
				if cpuCores > 0 {
					resources.NanoCPUs = int64(cpuCores * 1e9)
				}
				if memoryMb > 0 {
					memBytes := memoryMb * 1024 * 1024
					swapBytes := (memoryMb + swapMb) * 1024 * 1024
					resources.Memory = memBytes
					resources.MemorySwap = swapBytes
				}
				_, err := c.cli.ContainerUpdate(ctx, t, container.UpdateConfig{
					Resources: resources,
				})
				if err != nil {
					lastErr = err
				}
			}
			return lastErr
		}
	}

	switch action {
	case "start":
		target := c.ResolveContainer(ctx, containerName)
		return c.cli.ContainerStart(ctx, target, container.StartOptions{})
	case "stop":
		targets := c.ResolveAllContainers(ctx, containerName)
		var lastErr error
		for _, t := range targets {
			if err := c.cli.ContainerStop(ctx, t, container.StopOptions{}); err != nil {
				lastErr = err
			}
		}
		return lastErr
	case "restart":
		target := c.ResolveContainer(ctx, containerName)
		return c.cli.ContainerRestart(ctx, target, container.StopOptions{})
	case "remove", "delete":
		targets := c.ResolveAllContainers(ctx, containerName)
		var lastErr error
		for _, t := range targets {
			_ = c.cli.ContainerStop(ctx, t, container.StopOptions{})
			err := c.cli.ContainerRemove(ctx, t, container.RemoveOptions{Force: true})
			if err != nil && !strings.Contains(err.Error(), "No such container") && !strings.Contains(err.Error(), "not found") {
				lastErr = err
			}
		}
		return lastErr
	default:
		return fmt.Errorf("unsupported action: %s", action)
	}
}

// RawClient returns the underlying *client.Client for advanced operations.
func (c *Client) RawClient() *client.Client {
	return c.cli
}

// RebootHost requests a host system reboot via an ephemeral privileged container on the host Docker daemon.
// RunHostHelper spawns a privileged detached container that executes a shell command with access to host root and Docker socket.
func (c *Client) RunHostHelper(ctx context.Context, helperNamePrefix string, shellCmd string) error {
	_, _, err := c.runHostHelper(ctx, helperNamePrefix, shellCmd, false)
	return err
}

// RunHostHelperWait runs the same helper and waits for it, returning its combined output and exit code.
func (c *Client) RunHostHelperWait(ctx context.Context, helperNamePrefix string, shellCmd string) (string, int, error) {
	return c.runHostHelper(ctx, helperNamePrefix, shellCmd, true)
}

func (c *Client) runHostHelper(ctx context.Context, helperNamePrefix string, shellCmd string, wait bool) (string, int, error) {
	if c.cli == nil {
		return "", 0, fmt.Errorf("docker client not available")
	}

	imageToUse := AlpineImage
	if hostname, err := os.Hostname(); err == nil && hostname != "" {
		if cInspect, err := c.cli.ContainerInspect(ctx, hostname); err == nil && cInspect.Config != nil && cInspect.Config.Image != "" {
			imageToUse = cInspect.Config.Image
		}
	}

	candidates := []string{imageToUse, "ghcr.io/gettako/tako-agent:latest", AlpineImage}
	var lastErr error
	var createdID string

	for _, img := range candidates {
		containerName := fmt.Sprintf("%s-%d", helperNamePrefix, time.Now().UnixNano())
		resp, err := c.cli.ContainerCreate(
			ctx,
			&container.Config{
				Image:      img,
				Entrypoint: []string{"sh", "-c"},
				Cmd:        []string{shellCmd},
			},
			&container.HostConfig{
				Privileged:  true,
				PidMode:     "host",
				NetworkMode: "host",
				IpcMode:     "host",
				Binds: []string{
					"/:/host",
					"/var/run/docker.sock:/var/run/docker.sock",
					"/proc:/host-proc",
				},
				AutoRemove: !wait,
			},
			nil,
			nil,
			containerName,
		)
		if err == nil {
			createdID = resp.ID
			break
		}
		lastErr = err
	}

	if createdID == "" {
		return "", 0, fmt.Errorf("failed to create helper container: %w", lastErr)
	}

	if err := c.cli.ContainerStart(ctx, createdID, container.StartOptions{}); err != nil {
		_ = c.cli.ContainerRemove(ctx, createdID, container.RemoveOptions{Force: true})
		return "", 0, fmt.Errorf("failed to start helper container: %w", err)
	}
	if !wait {
		return "", 0, nil
	}

	defer c.cli.ContainerRemove(context.WithoutCancel(ctx), createdID, container.RemoveOptions{Force: true})
	waitCh, errCh := c.cli.ContainerWait(ctx, createdID, container.WaitConditionNotRunning)
	var exit int
	select {
	case res := <-waitCh:
		exit = int(res.StatusCode)
	case err := <-errCh:
		return "", 0, fmt.Errorf("waiting for helper container: %w", err)
	}
	logs, err := c.cli.ContainerLogs(ctx, createdID, container.LogsOptions{ShowStdout: true, ShowStderr: true})
	if err != nil {
		return "", exit, nil
	}
	defer logs.Close()
	var out bytes.Buffer
	_, _ = stdcopy.StdCopy(&out, &out, logs)
	return out.String(), exit, nil
}

// RebootHost schedules an orderly reboot of the host machine by trying
// privileged docker helper containers, sysrq triggers, and systemctl fallbacks.
func (c *Client) RebootHost(ctx context.Context) error {
	rebootCmd := `sync; (echo 1 > /host-proc/sys/kernel/sysrq 2>/dev/null || true); (echo b > /host-proc/sysrq-trigger 2>/dev/null || true); (chroot /host systemctl reboot 2>/dev/null || true); (chroot /host shutdown -r now 2>/dev/null || true); (chroot /host reboot 2>/dev/null || true); nsenter -t 1 -m -u -i -n -p reboot`
	return c.RunHostHelper(ctx, "tako-host-reboot", rebootCmd)
}

// TraefikImage is the pinned ingress image. Bump it deliberately per Tako release, in step with
// deploy/compose.*.yaml and install.sh (TestTraefikPinMatchesDeployFiles enforces that).
const TraefikImage = "traefik:v3.8.3"

// traefikUpdateCmd rewrites the image line of an existing node's compose file to the pinned tag
// first, because nodes installed before the pin still say traefik:latest and would otherwise pull it.
func traefikUpdateCmd() string {
	return fmt.Sprintf(`sync; chroot /host sh -c 'cd /opt/tako && f=compose.yaml && { [ -f $f ] || f=docker-compose.yml; } && (sed -i "s#image: traefik:.*#image: %[1]s#" $f || true) && (docker compose pull traefik 2>/dev/null || docker pull %[1]s 2>/dev/null || true) && (docker compose up -d traefik 2>/dev/null || docker restart tako-traefik || true)' 2>/dev/null || (docker pull %[1]s 2>/dev/null && docker restart tako-traefik 2>/dev/null || true)`, TraefikImage)
}

// UpdateTraefik initiates update of the Traefik ingress container while preserving certificates and dynamic routes.
func (c *Client) UpdateTraefik(ctx context.Context) error {
	return c.RunHostHelper(ctx, "tako-traefik-updater", traefikUpdateCmd())
}

// UninstallNode removes this machine's Tako stack by running the installer's --uninstall from a
// detached helper container (the agent cannot delete its own container while it runs). The
// installer copy is taken before running because the uninstall deletes /opt/tako/src.
func (c *Client) UninstallNode(ctx context.Context, purge bool) error {
	flags := "--uninstall --yes"
	if purge {
		flags += " --purge"
	}
	cmd := `sync; if [ -f /host/opt/tako/src/install.sh ]; then cp /host/opt/tako/src/install.sh /host/tmp/tako-uninstall.sh; else curl -fsSL https://gettako.dev/install.sh -o /host/tmp/tako-uninstall.sh; fi; chroot /host bash /tmp/tako-uninstall.sh ` + flags + `; rm -f /host/tmp/tako-uninstall.sh`
	return c.RunHostHelper(ctx, "tako-uninstaller", cmd)
}

// Close closes the Docker client connection.
func (c *Client) Close() error {
	if c.cli != nil {
		return c.cli.Close()
	}
	return nil
}

// GetCachedTelemetry returns the most recently collected container telemetry.
func (c *Client) GetCachedTelemetry() []*takov1.ContainerTelemetry {
	if c == nil {
		return nil
	}
	c.cachedTelemetryMu.RLock()
	defer c.cachedTelemetryMu.RUnlock()
	if len(c.cachedTelemetry) == 0 {
		return nil
	}
	res := make([]*takov1.ContainerTelemetry, len(c.cachedTelemetry))
	copy(res, c.cachedTelemetry)
	return res
}

// UpdateCachedTelemetry runs CollectContainersTelemetry and stores the result in cache.
func (c *Client) UpdateCachedTelemetry(ctx context.Context) ([]*takov1.ContainerTelemetry, error) {
	if c == nil || c.cli == nil {
		return nil, nil
	}
	res, err := c.CollectContainersTelemetry(ctx)
	// An empty result is a result: with every container gone, the last sample must not live on.
	if err == nil {
		c.cachedTelemetryMu.Lock()
		c.cachedTelemetry = res
		c.cachedTelemetryMu.Unlock()
	}
	return res, err
}

// CollectContainersTelemetry queries real-time cgroup telemetry from running containers concurrently.
func (c *Client) CollectContainersTelemetry(ctx context.Context) ([]*takov1.ContainerTelemetry, error) {
	if c.cli == nil {
		return nil, nil
	}

	running, err := c.cli.ContainerList(ctx, container.ListOptions{All: false})
	if err != nil {
		return nil, err
	}

	type targetContainer struct {
		cont        types.Container
		cName       string
		serviceID   string
		serviceSlug string
	}

	var targets []targetContainer
	for _, cont := range running {
		cName := ""
		if len(cont.Names) > 0 {
			cName = cont.Names[0]
		}

		serviceID := cont.Labels["tako.service.id"]
		serviceSlug := cont.Labels["tako.service.name"]
		if serviceSlug == "" {
			serviceSlug = composeProjectSlug(cont.Labels)
		}

		// Only monitor Tako application and database containers, and Fugu
		isTakoContainer := fugu.Owns(strings.TrimPrefix(cName, "/")) || serviceID != "" || serviceSlug != "" || strings.HasPrefix(strings.TrimPrefix(cName, "/"), "tako-app-")
		if !isTakoContainer {
			continue
		}

		serviceSlug = extractServiceSlug(cName, serviceSlug)
		targets = append(targets, targetContainer{
			cont:        cont,
			cName:       cName,
			serviceID:   serviceID,
			serviceSlug: serviceSlug,
		})
	}

	if len(targets) == 0 {
		return nil, nil
	}

	var mu sync.Mutex
	var results []*takov1.ContainerTelemetry
	var wg sync.WaitGroup

	for _, tgt := range targets {
		wg.Add(1)
		go func(t targetContainer) {
			defer wg.Done()

			// Per-container timeout so one slow container doesn't block others. The stats call must
			// be one-shot: the default waits about 2s for a second CPU sample and trips this timeout.
			statCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()

			state, health := t.cont.State, containerHealth(t.cont.Status)
			inspect, inspectErr := c.cli.ContainerInspect(statCtx, t.cont.ID)
			statsResp, err := c.cli.ContainerStatsOneShot(statCtx, t.cont.ID)
			if err != nil {
				// A restarting container has no stats but its state is what the console needs.
				if state == "restarting" {
					mu.Lock()
					item := &takov1.ContainerTelemetry{
						ContainerId: t.cont.ID,
						Name:        strings.TrimPrefix(t.cName, "/"),
						ServiceId:   t.serviceID,
						ServiceSlug: t.serviceSlug,
						State:       state,
						Health:      health,
					}
					if inspectErr == nil {
						applyRuntime(item, inspect)
					}
					results = append(results, item)
					mu.Unlock()
				}
				return
			}

			var stats container.StatsResponse
			decodeErr := json.NewDecoder(statsResp.Body).Decode(&stats)
			_ = statsResp.Body.Close()
			if decodeErr != nil && decodeErr != io.EOF {
				return
			}

			now := time.Now()
			c.prevMetricsMu.Lock()
			prev, hasPrev := c.prevMetrics[t.cont.ID]
			cpuTotal := stats.CPUStats.CPUUsage.TotalUsage
			var cpuPct float64
			if hasPrev && cpuTotal >= prev.cpuTotal {
				cpuPct = cpuPercent(cpuTotal-prev.cpuTotal, now.Sub(prev.recordedAt))
			} else if inspectErr == nil && inspect.ContainerJSONBase != nil && inspect.State != nil {
				// First sample of this run: average since the container started.
				if started, err := time.Parse(time.RFC3339Nano, inspect.State.StartedAt); err == nil {
					cpuPct = cpuPercent(cpuTotal, now.Sub(started))
				}
			}

			// Memory
			memUsed := stats.MemoryStats.Usage
			if cache, ok := stats.MemoryStats.Stats["inactive_file"]; ok && memUsed > cache {
				memUsed -= cache
			} else if cache, ok := stats.MemoryStats.Stats["total_inactive_file"]; ok && memUsed > cache {
				memUsed -= cache
			}
			memUsedMb := int64(memUsed / (1024 * 1024))
			memLimitMb := int64(stats.MemoryStats.Limit / (1024 * 1024))

			// Network
			var rxBytes, txBytes uint64
			for _, netStat := range stats.Networks {
				rxBytes += netStat.RxBytes
				txBytes += netStat.TxBytes
			}

			var rxKbps, txKbps float64
			if hasPrev {
				sec := now.Sub(prev.recordedAt).Seconds()
				if sec > 0 {
					if rxBytes >= prev.rxBytes {
						rxKbps = math.Round(((float64(rxBytes-prev.rxBytes)/1024.0)/sec)*100) / 100
					}
					if txBytes >= prev.txBytes {
						txKbps = math.Round(((float64(txBytes-prev.txBytes)/1024.0)/sec)*100) / 100
					}
				}
			}

			c.prevMetrics[t.cont.ID] = containerMetricSample{
				recordedAt: now,
				cpuTotal:   cpuTotal,
				rxBytes:    rxBytes,
				txBytes:    txBytes,
			}
			c.prevMetricsMu.Unlock()

			// Disk I/O
			var diskRead, diskWrite int64
			for _, entry := range stats.BlkioStats.IoServiceBytesRecursive {
				op := strings.ToLower(entry.Op)
				if op == "read" {
					diskRead += int64(entry.Value)
				} else if op == "write" {
					diskWrite += int64(entry.Value)
				}
			}

			item := &takov1.ContainerTelemetry{
				ContainerId:    t.cont.ID,
				Name:           strings.TrimPrefix(t.cName, "/"),
				ServiceId:      t.serviceID,
				ServiceSlug:    t.serviceSlug,
				CpuPercent:     cpuPct,
				MemoryUsedMb:   memUsedMb,
				MemoryLimitMb:  memLimitMb,
				NetworkRxKbps:  rxKbps,
				NetworkTxKbps:  txKbps,
				DiskReadBytes:  diskRead,
				DiskWriteBytes: diskWrite,
				State:          state,
				Health:         health,
			}
			if inspectErr == nil {
				applyRuntime(item, inspect)
			}

			mu.Lock()
			results = append(results, item)
			mu.Unlock()
		}(tgt)
	}

	wg.Wait()
	return results, nil
}

// cpuPercent converts CPU nanoseconds used over a period to a percentage, where 100 is one full core.
func cpuPercent(usedNanos uint64, over time.Duration) float64 {
	if over <= 0 {
		return 0
	}
	return math.Round(float64(usedNanos)/float64(over)*10000) / 100
}

// applyRuntime copies what Docker inspect knows about restarts and the last exit. The exit code and
// finish time are left empty for a container that has never exited: Docker reports 0 and the zero
// time there, which would read as a clean exit.
func applyRuntime(t *takov1.ContainerTelemetry, ins types.ContainerJSON) {
	t.RestartCount = int32(ins.RestartCount)
	applyAddresses(t, ins.NetworkSettings)
	applyComposeService(t, ins.Config)
	if ins.ContainerJSONBase == nil || ins.State == nil {
		return
	}
	t.StartedAt = dockerTime(ins.State.StartedAt)
	t.FinishedAt = dockerTime(ins.State.FinishedAt)
	if t.FinishedAt != "" {
		t.ExitCode = int32(ins.State.ExitCode)
		t.OomKilled = ins.State.OOMKilled
	}
}

// StableHost is the name a database service keeps on tako-network across deploys. Its container
// name changes with each one.
func StableHost(serviceSlug string) string { return "tako-app-" + serviceSlug }

// applyAddresses copies where the container can be reached. A host port that was taken is dropped
// at deploy, so what was asked for is not always there.
func applyAddresses(t *takov1.ContainerTelemetry, settings *types.NetworkSettings) {
	if settings == nil {
		return
	}
	if ep := settings.Networks["tako-network"]; ep != nil && t.ServiceSlug != "" && slices.Contains(ep.Aliases, StableHost(t.ServiceSlug)) {
		t.StableHost = StableHost(t.ServiceSlug)
	}
	for port, bindings := range settings.Ports {
		for _, b := range bindings {
			t.PublishedPorts = append(t.PublishedPorts, fmt.Sprintf("%s->%s", net.JoinHostPort(b.HostIP, b.HostPort), port))
		}
	}
	slices.Sort(t.PublishedPorts)
}

// applyComposeService copies which service of a Tako Compose stack this is and where it listens.
func applyComposeService(t *takov1.ContainerTelemetry, cfg *container.Config) {
	if cfg == nil || composeProjectSlug(cfg.Labels) == "" {
		return
	}
	t.ComposeService = cfg.Labels["com.docker.compose.service"]
	for port := range cfg.ExposedPorts {
		if port.Proto() == "tcp" {
			t.ExposedPorts = append(t.ExposedPorts, int32(port.Int()))
		}
	}
	slices.Sort(t.ExposedPorts)
}

// dockerTime returns Docker's timestamp as is, or empty for its "never happened" zero time.
func dockerTime(s string) string {
	if s == "" || strings.HasPrefix(s, "0001-01-01") {
		return ""
	}
	return s
}

// containerHealth reads the health status out of a container list "Status" such as
// "Up 3 minutes (unhealthy)" or "Up 5 seconds (health: starting)". Empty without a health check.
func containerHealth(status string) string {
	switch {
	case strings.Contains(status, "(unhealthy)"):
		return "unhealthy"
	case strings.Contains(status, "(healthy)"):
		return "healthy"
	case strings.Contains(status, "(health: starting)"):
		return "starting"
	}
	return ""
}

// composeProjectSlug is the service slug of a Compose container, read from its Compose project
// label ("tako-app-<slug>"). Compose containers carry no tako.service labels and their names end
// in "-<compose service>-<index>", which cannot be reduced to the slug reliably. It returns ""
// for a container outside a Tako Compose project.
func composeProjectSlug(labels map[string]string) string {
	project := labels["com.docker.compose.project"]
	if !strings.HasPrefix(project, "tako-app-") {
		return ""
	}
	return strings.TrimPrefix(project, "tako-app-")
}

// extractServiceSlug parses the canonical service identifier from a container name.
func extractServiceSlug(containerName, fallbackSlug string) string {
	if fallbackSlug != "" {
		return fallbackSlug
	}
	clean := strings.TrimPrefix(strings.TrimPrefix(containerName, "/"), "tako-app-")
	parts := strings.Split(clean, "-")
	if len(parts) > 1 {
		last := parts[len(parts)-1]
		if len(last) <= 8 || last == "preview" || last == "latest" {
			return strings.Join(parts[:len(parts)-1], "-")
		}
	}
	return clean
}

// ImageTag is the tag of an image reference, "v3.8.3" for "traefik:v3.8.3". An untagged reference,
// or one pinned by digest only, has no tag and gives "".
func ImageTag(image string) string {
	if i := strings.Index(image, "@"); i >= 0 {
		image = image[:i]
	}
	slash := strings.LastIndex(image, "/")
	colon := strings.LastIndex(image, ":")
	if colon < 0 || colon < slash {
		return ""
	}
	return image[colon+1:]
}

// TraefikVersions reports the tag the node's Traefik container runs and the tag this release pins.
func (c *Client) TraefikVersions(ctx context.Context) (current, pinned string, err error) {
	pinned = ImageTag(TraefikImage)
	if c == nil || c.cli == nil {
		return "", pinned, fmt.Errorf("docker client not available")
	}
	info, err := c.cli.ContainerInspect(ctx, "tako-traefik")
	if err != nil {
		return "", pinned, err
	}
	if info.Config != nil {
		current = ImageTag(info.Config.Image)
	}
	return current, pinned, nil
}

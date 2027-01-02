package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"gettako.dev/tako/agent/internal/buildinfo"
	"gettako.dev/tako/agent/internal/client"
	"gettako.dev/tako/agent/internal/deploy"
	"gettako.dev/tako/agent/internal/docker"
	"gettako.dev/tako/agent/internal/fugu"
	"gettako.dev/tako/agent/internal/metrics"
	"gettako.dev/tako/agent/internal/placeholder"
	"gettako.dev/tako/agent/internal/traefik"
	"gettako.dev/tako/agent/internal/upstream"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/filters"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// Config defines agent startup configuration including master connection parameters,
// node metadata, and heartbeat polling intervals.
type Config struct {
	MasterURL         string
	EnrollToken       string
	NodeName          string
	Role              string
	IPAddress         string
	PublicIP          string
	StateFile         string
	HeartbeatInterval time.Duration
	// CAFingerprint pins the master CA (hex SHA-256); required for first enrollment.
	CAFingerprint string
	// BootstrapDir optionally holds ca.crt and enroll-token written by a co-located master.
	BootstrapDir string
}

// State represents persistent node identity and credentials stored on disk
// so the agent can reconnect without re-enrolling from scratch.
type State struct {
	NodeID               string `json:"node_id"`
	CertPEM              string `json:"cert_pem"`
	KeyPEM               string `json:"key_pem"`
	CAFingerprint        string `json:"ca_fingerprint"`
	NextCAFingerprint    string `json:"next_ca_fingerprint,omitempty"`
	InitialCAFingerprint string `json:"initial_ca_fingerprint,omitempty"`
	// EnrolledWith is the hash of the last enrollment token spent, so a fresh token triggers re-enrollment.
	EnrolledWith string `json:"enrolled_with"`
}

// Daemon supervises worker node operations: registration handshake,
// periodic resource metric collection, and gRPC task stream processing.
type Daemon struct {
	cfg             Config
	grpcCli         *client.Client
	dockerCli       *docker.Client
	confirmed       bool // the master has acknowledged a heartbeat from this build
	collector       *metrics.Collector
	executor        *deploy.Executor
	mu              sync.RWMutex
	streamMu        sync.Mutex // Serializes gRPC stream writes to prevent HTTP/2 race conditions
	deployMu        sync.Mutex
	activeDeploys   map[string]context.CancelFunc
	state           State
	containerEvents containerEventQueue
	fugu            *fugu.Manager // nil without Docker
	placeholder     *placeholder.Page
	restoring       sync.Map // containerID -> true while a volume of it is written
}

func (d *Daemon) registerActiveDeploy(depID string, cancel context.CancelFunc) {
	if depID == "" || cancel == nil {
		return
	}
	d.deployMu.Lock()
	defer d.deployMu.Unlock()
	if d.activeDeploys == nil {
		d.activeDeploys = make(map[string]context.CancelFunc)
	}
	d.activeDeploys[depID] = cancel
}

// activeDeploymentIDs returns the deployments whose executor is running on this agent.
func (d *Daemon) activeDeploymentIDs() []string {
	d.deployMu.Lock()
	defer d.deployMu.Unlock()
	ids := make([]string, 0, len(d.activeDeploys))
	for id := range d.activeDeploys {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// defaultShutdownGrace is how long a stopping agent lets running deployments finish. The agent
// container's stop_grace_period must be longer, or Docker kills it first.
const defaultShutdownGrace = 5 * time.Minute

// deployTimeout is when the master gives up on a deployment, too. A variable for tests.
var deployTimeout = 15 * time.Minute

// removeWait is how long removing a service, or restoring its volume, waits for its running deploy to
// end, so that the deploy does not bring containers back afterwards. The master waits 15 seconds for some removals.
const removeWait = 10 * time.Second

func shutdownGrace() time.Duration {
	if v := os.Getenv("TAKO_SHUTDOWN_GRACE"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return defaultShutdownGrace
}

// waitForDeploys blocks until no deployment is running on this agent, or grace has passed.
// Without it, stopping the agent (for an update) kills a build or deploy halfway.
func (d *Daemon) waitForDeploys(grace time.Duration) {
	deadline := time.Now().Add(grace)
	logged := false
	for len(d.activeDeploymentIDs()) > 0 {
		if !time.Now().Before(deadline) {
			log.Printf("[tako-agent] shutdown grace over, leaving deployments %v to be reconciled by master", d.activeDeploymentIDs())
			return
		}
		if !logged {
			log.Printf("[tako-agent] waiting up to %v for deployments to finish: %v", grace, d.activeDeploymentIDs())
			logged = true
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// traefikDynamicDir is where the executor writes route files.
func traefikDynamicDir() string {
	if dir := os.Getenv("TAKO_TRAEFIK_DYNAMIC_DIR"); dir != "" {
		return dir
	}
	return "/etc/tako/traefik/dynamic"
}

func (d *Daemon) unregisterActiveDeploy(depID string) {
	if depID == "" {
		return
	}
	d.deployMu.Lock()
	defer d.deployMu.Unlock()
	delete(d.activeDeploys, depID)
}

func (d *Daemon) cancelActiveDeploy(depID string) bool {
	if depID == "" {
		return false
	}
	d.deployMu.Lock()
	cancel, ok := d.activeDeploys[depID]
	d.deployMu.Unlock()
	if ok && cancel != nil {
		cancel()
		return true
	}
	return false
}

// New initializes the agent Daemon, connecting to local Docker engine and preparing gRPC client stubs.
func New(cfg Config) (*Daemon, error) {
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = 3 * time.Second
	}
	if cfg.Role == "" {
		cfg.Role = "worker"
	}
	if cfg.BootstrapDir == "" {
		cfg.BootstrapDir = defaultBootstrapDir()
	}

	dockerCli, err := docker.New()
	if err != nil {
		log.Printf("[tako-agent] warning: docker client initialization failed (%v); continuing without docker", err)
	}

	d := &Daemon{
		cfg:           cfg,
		dockerCli:     dockerCli,
		collector:     metrics.NewCollector(),
		executor:      deploy.NewExecutor(dockerCli),
		placeholder:   placeholder.New(),
		activeDeploys: make(map[string]context.CancelFunc),
	}

	if dockerCli != nil {
		d.fugu = fugu.New(dockerCli.RawClient(), dockerCli.Exec, filepath.Join(filepath.Dir(cfg.StateFile), "fugu"), traefikDynamicDir())
	}

	d.loadState()
	if err := d.initClient(); err != nil {
		return nil, err
	}
	return d, nil
}

// initClient builds the master client pinned to the best known CA fingerprint and installs the stored certificate.
func (d *Daemon) initClient() error {
	fp, next := d.connectionPins()
	if fp == "" {
		fp = d.bootstrapFingerprint()
	}
	cli, err := client.New(client.Config{ServerAddr: d.cfg.MasterURL, CAFingerprint: fp, NextCAFingerprint: next})
	if err != nil {
		return fmt.Errorf("failed to initialize grpc client: %w", err)
	}
	if d.state.CertPEM != "" {
		if pair, _, err := client.LoadKeyPair(d.state.CertPEM, d.state.KeyPEM); err == nil {
			cli.SetCertificate(pair)
		}
	}
	d.grpcCli = cli
	return nil
}

// loadState reads persistent node ID and auth token from the state file on disk.
func (d *Daemon) loadState() {
	if d.cfg.StateFile == "" {
		return
	}
	data, err := os.ReadFile(d.cfg.StateFile)
	if err != nil {
		return
	}
	var s State
	if err := json.Unmarshal(data, &s); err == nil && s.NodeID != "" {
		d.state = s
		log.Printf("[tako-agent] loaded existing state: node_id=%s", s.NodeID)
	}
}

// saveState persists node ID and auth token to disk to survive agent restarts.
func (d *Daemon) saveState() error {
	if d.cfg.StateFile == "" {
		return nil
	}
	dir := filepath.Dir(d.cfg.StateFile)
	if dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	data, err := json.MarshalIndent(d.state, "", "  ")
	if err != nil {
		return err
	}
	// Written beside it first: a cut in the middle would lose the only certificate of the node.
	tmp := d.cfg.StateFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, d.cfg.StateFile)
}

// EnsureRegistered performs handshake with Master and refreshes node specs.
func (d *Daemon) EnsureRegistered(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	sysInfo := d.collector.GetSystemInfo(ctx)
	dockerVer := "unknown"
	if d.dockerCli != nil {
		if ver, err := d.dockerCli.Version(ctx); err == nil {
			dockerVer = ver
		}
	}

	req := &takov1.RegisterNodeRequest{
		Name:          d.cfg.NodeName,
		IpAddress:     d.cfg.IPAddress,
		PublicIp:      d.cfg.PublicIP,
		Role:          d.cfg.Role,
		CpuTotalCores: sysInfo.TotalCPUs,
		MemoryTotalMb: sysInfo.TotalMemoryMB,
		DiskTotalGb:   sysInfo.TotalDiskGB,
		DockerVersion: dockerVer,
		Os:            sysInfo.OS,
		KernelVersion: sysInfo.KernelVersion,
		IngressStatus: d.ingressStatus(ctx),
	}

	if err := d.ensureCertificate(ctx); err != nil {
		return err
	}
	req.NodeId = d.state.NodeID

	log.Printf("[tako-agent] registering node %s with master %s...", d.state.NodeID, d.cfg.MasterURL)
	resp, err := d.grpcCli.RegisterNode(ctx, req)
	if status.Code(err) == codes.Unauthenticated {
		// Revoked, superseded or expired certificate: a fresh enrollment token is the way back in.
		if d.hasUnspentToken() {
			d.state.CertPEM = ""
			if err := d.ensureCertificate(ctx); err != nil {
				return err
			}
			req.NodeId = d.state.NodeID
			resp, err = d.grpcCli.RegisterNode(ctx, req)
		}
	}
	if err != nil {
		return fmt.Errorf("node registration failed: %w", err)
	}

	log.Printf("[tako-agent] node registered successfully: id=%s status=%s", resp.GetNodeId(), resp.GetStatus())
	return nil
}

// Run starts the agent daemon loops (heartbeat & docker events) until ctx is cancelled.
func (d *Daemon) Run(ctx context.Context) error {
	if err := d.EnsureRegistered(ctx); err != nil {
		return fmt.Errorf("initial registration failed: %w", err)
	}

	// Start docker events watcher, background telemetry poller & periodic pruner if docker is present
	if d.dockerCli != nil {
		go d.watchDockerEvents(ctx)
		go d.pollTelemetry(ctx)
		go d.startPeriodicPruner(ctx)
		go d.fugu.FollowLog(ctx)
		go d.keepFugu(ctx)
	}

	if os.Getenv("TAKO_INGRESS") != "disabled" {
		go d.servePlaceholder(ctx)
	}

	// Start bi-directional task streaming loop with master
	go d.listenTasks(ctx)
	go d.renewLoop(ctx)

	log.Printf("[tako-agent] starting heartbeat loop (interval: %v)...", d.cfg.HeartbeatInterval)
	ticker := time.NewTicker(d.cfg.HeartbeatInterval)
	defer ticker.Stop()

	// Initial heartbeat immediately
	d.sendHeartbeat(ctx)

	for {
		select {
		case <-ctx.Done():
			log.Println("[tako-agent] stopping daemon...")
			d.waitForDeploys(shutdownGrace())
			return d.Close()
		case <-ticker.C:
			d.sendHeartbeat(ctx)
		}
	}
}

// pollTelemetry runs in the background to update cached container resource metrics.
func (d *Daemon) pollTelemetry(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	// Initial collection in background
	_, _ = d.dockerCli.UpdateCachedTelemetry(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = d.dockerCli.UpdateCachedTelemetry(ctx)
		}
	}
}

// ingressStatus reports whether Traefik is serving this node: "active" while tako-traefik runs,
// "disabled" for a worker installed with --no-traefik (TAKO_INGRESS=disabled), otherwise
// "degraded" (Traefik missing, stopped or restarting, e.g. ports 80/443 already taken).
// It returns "" when Docker is unavailable so the master keeps its last known value.
func (d *Daemon) ingressStatus(ctx context.Context) string {
	if d.dockerCli == nil {
		return ""
	}
	all, err := d.dockerCli.ListContainers(ctx, true)
	if err != nil {
		return ""
	}
	return IngressStatusFromContainers(all, os.Getenv("TAKO_INGRESS") == "disabled")
}

// IngressStatusFromContainers derives the ingress state from the node's containers.
func IngressStatusFromContainers(all []types.Container, disabled bool) string {
	for _, c := range all {
		for _, n := range c.Names {
			if strings.TrimPrefix(n, "/") == "tako-traefik" && c.State == "running" {
				return "active"
			}
		}
	}
	if disabled {
		return "disabled"
	}
	return "degraded"
}

// sendHeartbeat transmits node health, resource utilization (CPU, memory, disk, network),
// and active container states to the master server.
func (d *Daemon) sendHeartbeat(ctx context.Context) {
	snap := d.collector.Collect(ctx)

	d.mu.RLock()
	nodeID := d.state.NodeID
	d.mu.RUnlock()

	var containers []*takov1.ContainerTelemetry
	if d.dockerCli != nil {
		containers = d.dockerCli.GetCachedTelemetry()
		routes := make(map[string]map[string][]string)
		for i, c := range containers {
			if c.GetComposeService() == "" || c.GetServiceSlug() == "" || len(c.GetPublishedPorts()) == 0 {
				continue
			}
			slug := c.GetServiceSlug()
			byHost, seen := routes[slug]
			if !seen {
				byHost = traefik.ComposeRouteDomains(traefikDynamicDir(), slug)
				routes[slug] = byHost
			}
			if domains := byHost[strings.TrimPrefix(c.GetName(), "/")]; len(domains) > 0 {
				report := proto.CloneOf(c)
				report.ComposeRouteDomains = domains
				containers[i] = report
			}
		}
	}

	// Snapshot the active deployments before listing containers: a deployment missing from the
	// active list has then finished before the container list below was taken.
	activeDeployments := d.activeDeploymentIDs()
	var deploymentContainers []*takov1.DeploymentContainerState
	reportsDeployments := false
	if d.dockerCli != nil {
		if states, err := d.dockerCli.DeploymentContainerStates(ctx, traefikDynamicDir(), d.composeDeployment); err == nil {
			deploymentContainers = states
			reportsDeployments = true
		}
	}

	pendingEvents := d.containerEvents.drain()
	var fuguLog [][]byte
	fuguStatus := ""
	var fuguRules fugu.Rules
	if d.fugu != nil {
		fuguLog, fuguRules = d.fugu.Lines(), d.fugu.Rules()
		if all, err := d.dockerCli.ListContainers(ctx, true); err == nil {
			fuguStatus = fugu.Status(all)
		}
	}

	var fuguRulesAt int64
	if !fuguRules.CheckedAt.IsZero() {
		fuguRulesAt = fuguRules.CheckedAt.Unix()
	}

	req := &takov1.HeartbeatRequest{
		NodeId:        nodeID,
		CpuPercent:    snap.CPUPercent,
		MemoryUsedMb:  snap.MemoryUsedMB,
		DiskUsedGb:    snap.DiskUsedGB,
		NetworkRxKbps: snap.NetworkRxKBps,
		NetworkTxKbps: snap.NetworkTxKBps,
		UptimeSeconds: snap.UptimeSeconds,
		Timestamp:     snap.Timestamp,
		Containers:    containers,
		IngressStatus: d.ingressStatus(ctx),

		AgentCommit:    buildinfo.Commit,
		AgentChannel:   buildinfo.Channel,
		AgentBuildTime: buildinfo.BuildTime,

		ContainerEvents: pendingEvents,
		FuguLog:         fuguLog,
		FuguStatus:      fuguStatus,
		FuguRulesAt:     fuguRulesAt,
		FuguRulesError:  fuguRules.Error,

		ReportsDeployments:        reportsDeployments,
		ReportsComposeDeployments: reportsDeployments,
		ActiveDeploymentIds:       activeDeployments,
		DeploymentContainers:      deploymentContainers,
	}

	// Dedicated RPC context with 5s timeout
	rpcCtx, rpcCancel := context.WithTimeout(ctx, 5*time.Second)
	defer rpcCancel()

	var master peer.Peer
	resp, err := d.grpcCli.Heartbeat(rpcCtx, req, grpc.Peer(&master))
	if err != nil {
		d.containerEvents.requeue(pendingEvents)
		if !errors.Is(err, context.Canceled) {
			log.Printf("[tako-agent] warning: heartbeat failed: %v", err)
		}
		if status.Code(err) == codes.Unauthenticated || status.Code(err) == codes.NotFound {
			log.Printf("[tako-agent] heartbeat unauthenticated/not found, re-registering with master...")
			_ = d.EnsureRegistered(ctx)
		}
		return
	}

	if !resp.GetAcknowledged() {
		d.containerEvents.requeue(pendingEvents)
		log.Printf("[tako-agent] warning: heartbeat not acknowledged by master")
		return
	}
	if d.fugu != nil {
		d.fugu.Stored()
	}
	if err := d.syncCARotation(ctx, resp, master); err != nil {
		log.Printf("[tako-agent] warning: CA rotation will retry: %v", err)
	}
	d.confirmBuild(ctx)
}

// keepFugu repairs Fugu within half a minute, builds it again after an update of Tako, and looks for
// new detection rules once a day.
func (d *Daemon) keepFugu(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := d.fugu.Repair(ctx); err != nil && ctx.Err() == nil {
				log.Printf("[tako-agent] warning: repairing Fugu: %v", err)
				continue
			}
			if err := d.fugu.Update(ctx); err != nil && ctx.Err() == nil {
				log.Printf("[tako-agent] warning: updating Fugu, the old version keeps running: %v", err)
			}
			if err := d.fugu.UpdateRules(ctx); err != nil && ctx.Err() == nil {
				log.Printf("[tako-agent] warning: updating the rules of Fugu: %v", err)
			}
		}
	}
}

// confirmBuild leaves a note on the host that this build reached the master. The node's updater
// waits for it before it trusts an update, and rolls back when it never comes.
func (d *Daemon) confirmBuild(ctx context.Context) {
	if d.confirmed || d.cfg.StateFile == "" || buildinfo.Commit == "" {
		return
	}
	updated, err := writeBuildConfirmation(filepath.Dir(d.cfg.StateFile), buildinfo.Commit)
	if err != nil {
		log.Printf("[tako-agent] warning: could not record build confirmation: %v", err)
		return
	}
	d.confirmed = true
	if updated && d.dockerCli != nil {
		if err := d.dockerCli.ProtectComposeFile(ctx); err != nil {
			log.Printf("[tako-agent] warning: could not make the compose file private: %v", err)
		}
	}
}

// writeBuildConfirmation reports whether this build is another one than before.
func writeBuildConfirmation(dir, commit string) (bool, error) {
	path := filepath.Join(dir, "ota-confirmed")
	before, _ := os.ReadFile(path)
	return strings.TrimSpace(string(before)) != commit, os.WriteFile(path, []byte(commit+"\n"), 0o644)
}

// watchDockerEvents subscribes to the Docker daemon event bus to monitor container lifecycle changes.
// It resubscribes after a stream error: an OOM kill that happens while it is down would be lost.
func (d *Daemon) watchDockerEvents(ctx context.Context) {
	for ctx.Err() == nil {
		d.consumeDockerEvents(ctx)
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}

func (d *Daemon) consumeDockerEvents(ctx context.Context) {
	eventsChan, errChan := d.dockerCli.Events(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case err := <-errChan:
			if err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("[tako-agent] docker event stream warning: %v", err)
			}
			return
		case event := <-eventsChan:
			if event.Action == "die" || event.Action == "oom" || event.Action == "start" {
				log.Printf("[tako-agent] docker event: %s on container %s", event.Action, event.Actor.ID[:12])
			}
			if event.Action == "die" || event.Action == "start" {
				d.syncReplicaRouting(ctx, event.Actor.Attributes)
			}
			if event.Action == "oom" {
				d.containerEvents.push(&takov1.ContainerEvent{
					ContainerName: event.Actor.Attributes["name"],
					Kind:          "oom",
					Timestamp:     event.Time,
				})
			}
		}
	}
}

// syncReplicaRouting keeps a multi-replica service's load balancer in step with which replicas
// run: a replica that died (docker kill, crash) stops receiving requests until it runs again.
func (d *Daemon) syncReplicaRouting(ctx context.Context, attrs map[string]string) {
	serviceName, depID := attrs["tako.service.name"], attrs["tako.deployment.id"]
	if attrs["tako.replica.index"] == "" || serviceName == "" || depID == "" {
		return
	}
	all, err := d.dockerCli.ListContainers(ctx, true)
	if err != nil {
		return
	}
	var names []string
	running := map[string]bool{}
	for _, c := range all {
		if c.Labels["tako.deployment.id"] != depID || c.Labels["tako.replica.index"] == "" || len(c.Names) == 0 {
			continue
		}
		name := strings.TrimPrefix(c.Names[0], "/")
		names = append(names, name)
		running[name] = c.State == "running"
	}
	sort.Strings(names)
	dynamicDir := os.Getenv("TAKO_TRAEFIK_DYNAMIC_DIR")
	if dynamicDir == "" {
		dynamicDir = "/etc/tako/traefik/dynamic"
	}
	wrote, err := traefik.SyncServerHosts(dynamicDir, serviceName, names, func(h string) bool { return running[h] })
	if err != nil {
		log.Printf("[tako-agent] replica routing sync for %s failed: %v", serviceName, err)
	} else if wrote {
		log.Printf("[tako-agent] replica routing for %s updated after %s on %s", serviceName, attrs["name"], depID)
	}
}

// Close gracefully closes the Docker engine and gRPC connections.
func (d *Daemon) Close() error {
	if d.dockerCli != nil {
		_ = d.dockerCli.Close()
	}
	if d.grpcCli != nil {
		return d.grpcCli.Close()
	}
	return nil
}

// listenTasks maintains a persistent bi-directional gRPC stream to receive master commands
// (deployments, exec commands, container stop/start/restart, logs).
func (d *Daemon) listenTasks(ctx context.Context) {
	reconnectAttempts := 0
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		d.mu.RLock()
		nodeID := d.state.NodeID
		d.mu.RUnlock()

		if nodeID == "" {
			time.Sleep(1 * time.Second)
			continue
		}

		log.Printf("[tako-agent] connecting to master task stream (node: %s)...", nodeID)
		stream, err := d.grpcCli.AgentClient().StreamTasks(ctx)
		if err != nil {
			backoff := time.Duration(1<<reconnectAttempts) * time.Second
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
			jitter := time.Duration(time.Now().UnixNano()%1000) * time.Millisecond
			sleepDuration := backoff + jitter
			reconnectAttempts++

			if !errors.Is(err, context.Canceled) {
				log.Printf("[tako-agent] warning: failed to connect task stream: %v (retrying in %v)", err, sleepDuration)
			}
			if status.Code(err) == codes.Unauthenticated {
				log.Printf("[tako-agent] task stream unauthenticated, re-registering with master...")
				_ = d.EnsureRegistered(ctx)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(sleepDuration):
				continue
			}
		}

		reconnectAttempts = 0

		// Initial greeting/handshake
		_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
			TaskId: "handshake",
			NodeId: nodeID,
		})

		log.Printf("[tako-agent] task stream established with master")

		// Shells belong to this stream: without it nobody can see or close them.
		streamCtx, endStream := context.WithCancel(ctx)
		shells := newTerminals(streamCtx, d.openShell, func(taskID string, out *takov1.TerminalOutput) error {
			return d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_TerminalOutput{TerminalOutput: out},
			})
		})

		for {
			task, err := stream.Recv()
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					log.Printf("[tako-agent] task stream interrupted: %v (reconnecting...)", err)
				}
				if status.Code(err) == codes.Unauthenticated {
					log.Printf("[tako-agent] task stream session unauthenticated, re-registering with master...")
					_ = d.EnsureRegistered(ctx)
				}
				break
			}

			if task == nil {
				continue
			}

			if in := task.GetTerminal(); in != nil {
				shells.handle(task.GetTaskId(), in)
				continue
			}
			go d.handleTask(ctx, stream, task)
		}
		endStream()
	}
}

// sendTaskResult thread-safely sends a task result or log chunk over the gRPC stream.
func (d *Daemon) sendTaskResult(stream takov1.AgentService_StreamTasksClient, res *takov1.AgentTaskResult) error {
	d.streamMu.Lock()
	defer d.streamMu.Unlock()
	return stream.Send(res)
}

// errString extracts error message text safely handling nil errors.
func errString(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}

// handleTask dispatches an incoming task from master to the appropriate executor subsystem.
func (d *Daemon) handleTask(ctx context.Context, stream takov1.AgentService_StreamTasksClient, task *takov1.MasterTask) {
	taskID := task.GetTaskId()
	d.mu.RLock()
	nodeID := d.state.NodeID
	d.mu.RUnlock()

	sendDeployLog := func(chunk *takov1.DeployLogChunk) {
		_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
			TaskId: taskID,
			NodeId: nodeID,
			Result: &takov1.AgentTaskResult_DeployLog{
				DeployLog: chunk,
			},
		})
	}

	switch t := task.GetTask().(type) {
	case *takov1.MasterTask_Deploy:
		deployReq := t.Deploy
		depKey := deployReq.GetDeploymentId()
		if depKey == "" {
			depKey = taskID
		}
		// A deploy outlives a shutdown signal so it can finish (see waitForDeploys); only an
		// explicit cancel-deploy stops it, or its time limit in case that never arrives.
		deployCtx, deployCancel := context.WithTimeout(context.WithoutCancel(ctx), deployTimeout)
		d.registerActiveDeploy(depKey, deployCancel)
		defer func() {
			d.unregisterActiveDeploy(depKey)
			deployCancel()
		}()

		log.Printf("[tako-agent] executing deploy task %s for service %s", taskID, deployReq.GetServiceName())
		if err := d.executor.ExecuteDeployWithCallback(deployCtx, deployReq, sendDeployLog); err != nil {
			replaced, untouched := errors.Is(err, deploy.ErrContainersReplaced), deploy.PreviousUntouched(err)
			// The master waits for this after a cancel: nothing of the deploy runs any more.
			if ctxErr := deployCtx.Err(); ctxErr != nil {
				cause := "it was cancelled"
				if errors.Is(ctxErr, context.DeadlineExceeded) {
					cause = fmt.Sprintf("it did not finish within %v", deployTimeout)
				}
				if errors.Is(err, ctxErr) {
					err = errors.New(cause)
				} else {
					err = fmt.Errorf("%s: %w", cause, err)
				}
			}
			sendDeployLog(&takov1.DeployLogChunk{
				DeploymentId:       deployReq.GetDeploymentId(),
				Step:               "Error",
				Message:            fmt.Sprintf("Deployment failed: %v", err),
				Timestamp:          time.Now().Unix(),
				IsError:            true,
				ContainersReplaced: replaced,
				PreviousUntouched:  untouched,
			})
		} else if env := deployReq.GetEnvVars(); env["_TAKO_COMPOSE_FILE"] != "" || env["_TAKO_COMPOSE_FROM_GIT"] == "1" {
			if err := d.recordComposeDeployment(deployReq); err != nil {
				log.Printf("[tako-agent] could not record that %s runs deployment %s: %v", deployReq.GetServiceName(), depKey, err)
			}
		}

	case *takov1.MasterTask_Exec:
		execReq := t.Exec
		if d.dockerCli == nil {
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ExecResult{
					ExecResult: &takov1.ExecCommandResponse{
						ExitCode: 1,
						Error:    "docker client not available",
					},
				},
			})
			return
		}

		exitCode, err := d.dockerCli.ExecStream(ctx, execReq.GetContainerId(), execReq.GetCommand(), execReq.GetStdin(), func(chunk string) {
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ExecResult{
					ExecResult: &takov1.ExecCommandResponse{
						ExitCode: -1,
						Output:   chunk,
					},
				},
			})
		})

		_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
			TaskId: taskID,
			NodeId: nodeID,
			Result: &takov1.AgentTaskResult_ExecResult{
				ExecResult: &takov1.ExecCommandResponse{
					ExitCode: int32(exitCode),
					Error:    errString(err),
				},
			},
		})

	case *takov1.MasterTask_ContainerAction:
		actionReq := t.ContainerAction
		containerID, action := actionReq.GetContainerId(), actionReq.GetAction()

		if action == "reboot-node" || (containerID == "host" && (action == "reboot" || action == "reboot-node")) {
			log.Printf("[tako-agent] received host reboot command for node %s", nodeID)
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{
						Success: true,
						Message: "host reboot scheduled",
					},
				},
			})

			go func() {
				time.Sleep(1 * time.Second)
				d.executeHostReboot()
			}()
			return
		}

		if action == "uninstall-node" {
			ok, msg := d.scheduleUninstall(containerID == "purge")
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Success: ok, Message: msg},
				},
			})
			return
		}

		if action == "ota-preflight" {
			ok, msg := d.otaPreflight(ctx, containerID)
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Success: ok, Message: msg},
				},
			})
			return
		}

		if action == "ota-status" {
			msg, _ := os.ReadFile(d.otaStatusPath())
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Success: true, Message: strings.TrimSpace(string(msg))},
				},
			})
			return
		}

		if action == "ota-update" {
			ok, msg := d.scheduleOTAUpdate(containerID)
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Success: ok, Message: msg},
				},
			})
			return
		}

		if action == PruneActionPrefix || strings.HasPrefix(action, PruneActionPrefix+":") {
			ok, msg := d.runPrune(ctx, action)
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Success: ok, Message: msg},
				},
			})
			return
		}

		if action == "traefik-version" {
			cur, pinned, verErr := d.dockerCli.TraefikVersions(context.Background())
			raw, _ := json.Marshal(map[string]string{"current": cur, "pinned": pinned})
			msg := string(raw)
			if verErr != nil {
				msg = verErr.Error()
			}
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Success: verErr == nil, Message: msg},
				},
			})
			return
		}

		if action == "reload-traefik" {
			ok, msg := true, "Traefik restarted"
			if err := d.dockerCli.ReloadTraefik(ctx); err != nil {
				ok, msg = false, err.Error()
			}
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Success: ok, Message: msg},
				},
			})
			return
		}

		if action == "update-traefik" {
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{
						Success: true,
						Message: "traefik update scheduled",
					},
				},
			})

			go func() {
				time.Sleep(1 * time.Second)
				d.executeTraefikUpdate()
			}()
			return
		}

		if action == "cancel-deploy" {
			cancelled := d.cancelActiveDeploy(containerID)
			msg := "deployment cancellation signalled"
			if !cancelled {
				msg = "deployment not active on node"
			}
			log.Printf("[tako-agent] cancel-deploy for %s: %s", containerID, msg)
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{
						Success: true,
						Message: msg,
					},
				},
			})
			return
		}

		if strings.HasPrefix(action, docker.VolumeBackupActionPrefix) {
			var payload docker.VolumeBackupPayload
			rawPayload := strings.TrimPrefix(action, docker.VolumeBackupActionPrefix)
			var actResp *takov1.ContainerActionResponse
			if err := json.Unmarshal([]byte(rawPayload), &payload); err != nil {
				actResp = &takov1.ContainerActionResponse{Success: false, Message: "invalid volume backup payload: " + err.Error()}
			} else if res, err := docker.ExecuteVolumeBackup(ctx, d.dockerCli, payload); err != nil {
				actResp = &takov1.ContainerActionResponse{Success: false, Message: err.Error()}
			} else {
				resBytes, _ := json.Marshal(res)
				actResp = &takov1.ContainerActionResponse{Success: true, Message: string(resBytes)}
			}
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: actResp,
				},
			})
			return
		}

		if rawPayload, ok := strings.CutPrefix(action, docker.VolumeBackupDeleteActionPrefix); ok {
			var payload docker.VolumeBackupDeletePayload
			err := json.Unmarshal([]byte(rawPayload), &payload)
			if err == nil {
				err = docker.DeleteVolumeBackup(payload)
			}
			actResp := &takov1.ContainerActionResponse{Success: err == nil}
			if err != nil {
				actResp.Message = err.Error()
			}
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: actResp,
				},
			})
			return
		}

		if strings.HasPrefix(action, docker.VolumeRestoreActionPrefix) {
			var payload docker.VolumeRestorePayload
			rawPayload := strings.TrimPrefix(action, docker.VolumeRestoreActionPrefix)
			var actResp *takov1.ContainerActionResponse
			if err := json.Unmarshal([]byte(rawPayload), &payload); err != nil {
				actResp = &takov1.ContainerActionResponse{Success: false, Message: "invalid volume restore payload: " + err.Error()}
			} else if err := d.restoreVolume(ctx, containerID, payload); err != nil {
				actResp = &takov1.ContainerActionResponse{Success: false, Message: err.Error()}
			} else {
				actResp = &takov1.ContainerActionResponse{Success: true, Message: "volume restored successfully"}
			}
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: actResp,
				},
			})
			return
		}

		if rawPayload, ok := strings.CutPrefix(action, traefik.CertificateCheckActionPrefix); ok {
			var domains []string
			actResp := &takov1.ContainerActionResponse{}
			if err := json.Unmarshal([]byte(rawPayload), &domains); err != nil {
				actResp.Message = "invalid certificate check payload"
			} else {
				infos := traefik.CheckCertificates(ctx, traefik.TLSAddrs, domains)
				traefik.AddACMEErrors(infos, func() string { return d.dockerCli.TraefikLog(ctx) })
				resBytes, _ := json.Marshal(infos)
				actResp.Success, actResp.Message = true, string(resBytes)
			}
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: actResp,
				},
			})
			return
		}

		if action == docker.DiagnosticsAction {
			readCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			resBytes, _ := json.Marshal(d.dockerCli.Diagnose(readCtx))
			cancel()
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Success: true, Message: string(resBytes)},
				},
			})
			return
		}

		if action == docker.IngressPortsAction {
			actResp := &takov1.ContainerActionResponse{}
			readCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
			owners, err := d.dockerCli.IngressPorts(readCtx)
			cancel()
			if err != nil {
				actResp.Message = err.Error()
			} else {
				resBytes, _ := json.Marshal(owners)
				actResp.Success, actResp.Message = true, string(resBytes)
			}
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: actResp,
				},
			})
			return
		}

		if action == docker.DiskUsageAction {
			actResp := &takov1.ContainerActionResponse{}
			readCtx, cancel := context.WithTimeout(ctx, 110*time.Second)
			usage, err := d.dockerCli.DiskUsage(readCtx)
			cancel()
			if err != nil {
				actResp.Message = err.Error()
			} else {
				resBytes, _ := json.Marshal(usage)
				actResp.Success, actResp.Message = true, string(resBytes)
			}
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: actResp,
				},
			})
			return
		}

		if action == docker.ComposeVolumesAction {
			actResp := &takov1.ContainerActionResponse{}
			listCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
			volumes, err := d.dockerCli.ComposeVolumes(listCtx, deploy.ComposeProjectName(containerID))
			cancel()
			if err != nil {
				actResp.Message = err.Error()
			} else {
				resBytes, _ := json.Marshal(volumes)
				actResp.Success, actResp.Message = true, string(resBytes)
			}
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: actResp,
				},
			})
			return
		}

		if rawPayload, ok := strings.CutPrefix(action, docker.ImageCheckActionPrefix); ok {
			var payload docker.ImageCheckRequest
			actResp := &takov1.ContainerActionResponse{}
			if err := json.Unmarshal([]byte(rawPayload), &payload); err != nil {
				actResp.Message = "invalid image check payload"
			} else {
				checkCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
				res, err := d.dockerCli.CheckImageUpdate(checkCtx, payload)
				cancel()
				if err != nil {
					actResp.Message = err.Error()
				} else {
					resBytes, _ := json.Marshal(res)
					actResp.Success, actResp.Message = true, string(resBytes)
				}
			}
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: actResp,
				},
			})
			return
		}

		if strings.HasPrefix(action, SyncPlaceholdersActionPrefix) {
			var syncErr error
			if os.Getenv("TAKO_INGRESS") != "disabled" {
				syncErr = applyPlaceholderSync(d.placeholder, traefikDynamicDir(), traefik.PlaceholderURL(), action)
			}
			msg := "placeholder routes synchronized"
			if syncErr != nil {
				msg = syncErr.Error()
			}
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Success: syncErr == nil, Message: msg},
				},
			})
			return
		}

		if rawPayload, ok := strings.CutPrefix(action, TraefikFilesActionPrefix); ok {
			ok, msg := d.runTraefikFiles(ctx, rawPayload)
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Success: ok, Message: msg},
				},
			})
			return
		}

		if action == DomainAuthProbeAction || action == RateLimitProbeAction || action == "maintenance-bypass-probe" || action == "maintenance-bypass-path-probe" {
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Success: true, Message: "supported"},
				},
			})
			return
		}

		forFugu, isFugu := strings.CutPrefix(action, fugu.ActionPrefix)
		forPro, isPro := strings.CutPrefix(action, fugu.ProActionPrefix)
		forgotten, isForget := strings.CutPrefix(action, fugu.ForgetActionPrefix)
		forAddon, isAddon := strings.CutPrefix(action, fugu.AddonActionPrefix)
		samples, isTest := strings.CutPrefix(action, fugu.TestActionPrefix)
		if isFugu || isPro || isForget || isAddon || isTest {
			msg, err := "", errors.New("docker client not available")
			if d.fugu != nil && isFugu {
				msg, err = d.fugu.Handle(ctx, forFugu)
			} else if d.fugu != nil && isForget {
				err = d.fugu.Forget(ctx, forgotten)
			} else if d.fugu != nil && isAddon {
				msg, err = d.fugu.HandleAddon(ctx, forAddon)
			} else if d.fugu != nil && isTest {
				msg, err = d.fugu.Test(ctx, samples)
			} else if d.fugu != nil {
				err = d.fugu.HandlePro(ctx, forPro)
			}
			if err != nil {
				msg = err.Error()
			}
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Success: err == nil, Message: msg},
				},
			})
			return
		}

		if address, ok := strings.CutPrefix(action, upstream.ActionPrefix); ok {
			own, err := d.ownNetworks(ctx)
			msg := fmt.Sprintf("the addresses of this node are unknown: %v", err)
			if err == nil {
				found, _ := json.Marshal(upstream.Check(ctx, address, own))
				msg = string(found)
			}
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Success: err == nil, Message: msg},
				},
			})
			return
		}

		if strings.HasPrefix(action, SyncRoutesActionPrefix) {
			dynamicDir := os.Getenv("TAKO_TRAEFIK_DYNAMIC_DIR")
			if dynamicDir == "" {
				dynamicDir = "/etc/tako/traefik/dynamic"
			}
			syncErr := ApplyRouteSyncAction(ctx, d.dockerCli, dynamicDir, containerID, action)
			msg := "traefik routes synchronized"
			if syncErr != nil {
				msg = syncErr.Error()
			}
			_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
				TaskId: taskID,
				NodeId: nodeID,
				Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{
						Success: syncErr == nil,
						Message: msg,
					},
				},
			})
			return
		}

		if action == "remove" || action == "delete" {
			waitCtx, cancel := context.WithTimeout(ctx, removeWait)
			unlock, err := d.executor.LockService(waitCtx, containerID)
			cancel()
			if err != nil {
				log.Printf("[tako-agent] removing %s while a deploy of it still runs", containerID)
			} else {
				defer unlock()
			}
		}

		err := d.refuseDuringRestore(containerID, action)
		if err != nil {
			// said below
		} else if handled, cErr := deploy.ExecuteComposeAction(ctx, containerID, action); handled {
			err = cErr
			if action == "remove" || action == "delete" {
				dynamicDir := os.Getenv("TAKO_TRAEFIK_DYNAMIC_DIR")
				if dynamicDir == "" {
					dynamicDir = "/etc/tako/traefik/dynamic"
				}
				_ = traefik.RemoveDynamicConfig(dynamicDir, strings.TrimPrefix(containerID, "tako-app-"))
			}
		} else if d.dockerCli != nil {
			err = d.dockerCli.ContainerAction(ctx, containerID, action)
			if action == "remove" || action == "delete" {
				dynamicDir := os.Getenv("TAKO_TRAEFIK_DYNAMIC_DIR")
				if dynamicDir == "" {
					dynamicDir = "/etc/tako/traefik/dynamic"
				}
				_ = traefik.RemoveDynamicConfig(dynamicDir, strings.TrimPrefix(containerID, "tako-app-"))
			}
		} else {
			err = fmt.Errorf("docker client not available")
		}
		msg := "action executed successfully"
		if err != nil {
			msg = err.Error()
		}
		_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
			TaskId: taskID,
			NodeId: nodeID,
			Result: &takov1.AgentTaskResult_ContainerActionResult{
				ContainerActionResult: &takov1.ContainerActionResponse{
					Success: err == nil,
					Message: msg,
				},
			},
		})

	case *takov1.MasterTask_ContainerLogs:
		logsReq := t.ContainerLogs
		logs, err := "", fmt.Errorf("docker client not available")
		if d.dockerCli != nil {
			logs, err = d.dockerCli.Logs(ctx, logsReq.GetContainerId(), int(logsReq.GetTailLines()))
		}
		_ = d.sendTaskResult(stream, &takov1.AgentTaskResult{
			TaskId: taskID,
			NodeId: nodeID,
			Result: &takov1.AgentTaskResult_ContainerLogsResult{
				ContainerLogsResult: &takov1.ContainerLogsResponse{
					Logs:  logs,
					Error: errString(err),
				},
			},
		})
	}
}

// restoreVolume keeps deploys of the service out while its volume is wiped and written. The master
// does so too, but forgets it when it restarts.
func (d *Daemon) restoreVolume(ctx context.Context, containerID string, payload docker.VolumeRestorePayload) error {
	waitCtx, cancel := context.WithTimeout(ctx, removeWait)
	defer cancel()
	unlock, err := d.executor.LockService(waitCtx, containerID)
	if err != nil {
		return errors.New("a deploy of the service is still running, the volume was not touched")
	}
	defer unlock()
	d.restoring.Store(containerID, true)
	defer d.restoring.Delete(containerID)
	return docker.ExecuteVolumeRestore(ctx, d.dockerCli, payload)
}

// refuseDuringRestore keeps a service from starting on a volume that is only half written.
func (d *Daemon) refuseDuringRestore(containerID, action string) error {
	if _, busy := d.restoring.Load(containerID); busy && (action == "start" || action == "restart") {
		return errors.New("a volume of this service is being restored")
	}
	return nil
}

// executeHostReboot schedules an orderly reboot of the host machine by trying
// privileged docker helper containers, sysrq triggers, and systemctl fallbacks.
func (d *Daemon) executeHostReboot() {
	log.Printf("[tako-agent] executing host reboot sequence...")

	// 1. Docker client privileged reboot helper container
	if d.dockerCli != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := d.dockerCli.RebootHost(ctx); err == nil {
			log.Printf("[tako-agent] host reboot helper container launched successfully via Docker socket")
			return
		} else {
			log.Printf("[tako-agent] docker reboot helper container error: %v", err)
		}
	}

	// 2. Direct docker CLI fallback if installed
	if _, err := exec.LookPath("docker"); err == nil {
		log.Printf("[tako-agent] attempting host reboot via docker CLI fallback...")
		rebootCmd := `sync; (echo 1 > /host-proc/sys/kernel/sysrq 2>/dev/null || true); (echo b > /host-proc/sysrq-trigger 2>/dev/null || true); (chroot /host systemctl reboot 2>/dev/null || true); (chroot /host shutdown -r now 2>/dev/null || true); (chroot /host reboot 2>/dev/null || true); nsenter -t 1 -m -u -i -n -p reboot`
		_ = exec.Command("docker", "run", "--rm", "--privileged", "--pid=host", "-v", "/:/host", "-v", "/proc:/host-proc", docker.AlpineImage, "sh", "-c", rebootCmd).Run()
	}

	// 3. Host direct proc sysrq (if /host-sysrq-trigger or /proc/sysrq-trigger writable)
	if err := os.WriteFile("/host-sysrq-trigger", []byte("b"), 0644); err == nil {
		return
	}
	_ = os.WriteFile("/proc/sysrq-trigger", []byte("s"), 0644)
	_ = os.WriteFile("/proc/sysrq-trigger", []byte("b"), 0644)

	// 4. Host direct commands (for non-containerized standalone agent)
	if err := exec.Command("systemctl", "reboot").Run(); err == nil {
		return
	}
	if err := exec.Command("shutdown", "-r", "now").Run(); err == nil {
		return
	}
	if err := exec.Command("reboot").Run(); err == nil {
		return
	}
}

// otaStatusPath is where the node's updater leaves its verdict; the host path is /opt/tako/data/agent.
func (d *Daemon) otaStatusPath() string {
	return filepath.Join(filepath.Dir(d.cfg.StateFile), "ota-status.json")
}

// composeRecordPath is where the agent keeps which deployment a Compose project runs. It survives a
// new agent container, so a master that was away during the deploy can still learn the result.
func (d *Daemon) composeRecordPath(project string) string {
	return filepath.Join(filepath.Dir(d.cfg.StateFile), "compose-deployments", project)
}

// recordComposeDeployment notes that a stack passed its deployment.
func (d *Daemon) recordComposeDeployment(req *takov1.DeployRequest) error {
	name := req.GetServiceName()
	if name == "" {
		name = req.GetServiceId()
	}
	path := d.composeRecordPath(deploy.ComposeProjectName(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(req.GetDeploymentId()), 0o600)
}

// composeDeployment returns the deployment a Compose project runs, or "" when none was recorded.
func (d *Daemon) composeDeployment(project string) string {
	b, err := os.ReadFile(d.composeRecordPath(project))
	if err != nil {
		return ""
	}
	return string(b)
}

// otaPreflight says whether this node can take an update, and why not when it cannot.
func (d *Daemon) otaPreflight(ctx context.Context, channel string) (bool, string) {
	if d.dockerCli == nil {
		return false, "docker is not available to the agent"
	}
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	reason, err := d.dockerCli.OTAPreflight(ctx, channel)
	if err != nil {
		return false, "could not run the check: " + err.Error()
	}
	return reason == "", reason
}

// scheduleOTAUpdate launches the node's updater for commit. The updater builds with everything
// still running, so starting it before the result is sent is safe and lets a failure to start be
// reported. The master updates the control plane too; any other node only its agent.
func (d *Daemon) scheduleOTAUpdate(commit string) (bool, string) {
	if d.dockerCli == nil {
		return false, "docker is not available on this node"
	}
	_ = os.Remove(d.otaStatusPath()) // a verdict left by an earlier run must not pass for this one
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := d.dockerCli.OTAUpdate(ctx, commit, d.cfg.Role == "leader"); err != nil {
		log.Printf("[tako-agent] ota update to %s did not start: %v", commit, err)
		return false, err.Error()
	}
	return true, "update started"
}

// scheduleUninstall starts the host uninstall after the result has been sent. The master's own agent
// never uninstalls itself from the console: that would take the control plane down.
func (d *Daemon) scheduleUninstall(purge bool) (bool, string) {
	if d.cfg.Role == "leader" {
		return false, "refusing to uninstall the master node from the console; run the uninstaller on the master host"
	}
	if d.dockerCli == nil {
		return false, "docker is not available on this node"
	}
	go func() {
		time.Sleep(1 * time.Second)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := d.dockerCli.UninstallNode(ctx, purge); err != nil {
			log.Printf("[tako-agent] uninstall helper failed to start: %v", err)
		}
	}()
	return true, "uninstall scheduled"
}

// executeTraefikUpdate initiates update of the Traefik ingress container.
func (d *Daemon) executeTraefikUpdate() {
	log.Printf("[tako-agent] executing Traefik ingress update sequence...")

	if d.dockerCli != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := d.dockerCli.UpdateTraefik(ctx); err == nil {
			log.Printf("[tako-agent] traefik updater container launched successfully")
			return
		} else {
			log.Printf("[tako-agent] warning: docker UpdateTraefik helper error: %v", err)
		}
	}
}

// startPeriodicPruner periodically cleans up dangling Docker images to reclaim disk space.
func (d *Daemon) startPeriodicPruner(ctx context.Context) {
	pruneInterval := 12 * time.Hour
	if intervalStr := os.Getenv("TAKO_DOCKER_PRUNE_INTERVAL"); intervalStr != "" {
		if parsed, err := time.ParseDuration(intervalStr); err == nil && parsed > 0 {
			pruneInterval = parsed
		}
	}

	ticker := time.NewTicker(pruneInterval)
	defer ticker.Stop()

	log.Printf("[tako-agent] starting periodic Docker prune worker (interval: %v)", pruneInterval)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.PruneDanglingImages(ctx)
		}
	}
}

// PruneDanglingImages cleans up dangling docker images.
func (d *Daemon) PruneDanglingImages(ctx context.Context) {
	if d.dockerCli == nil {
		return
	}
	pruneFilters := filters.NewArgs()
	pruneFilters.Add("dangling", "true")
	report, err := d.dockerCli.RawClient().ImagesPrune(ctx, pruneFilters)
	if err != nil {
		log.Printf("[tako-agent] docker images prune failed: %v", err)
		return
	}
	if report.SpaceReclaimed > 0 || len(report.ImagesDeleted) > 0 {
		log.Printf("[tako-agent] docker images prune completed: reclaimed %d bytes (%d images removed)",
			report.SpaceReclaimed, len(report.ImagesDeleted))
	}
}

// SyncRoutesActionPrefix identifies a ContainerAction payload that updates Traefik dynamic
// routing in place without restarting containers or triggering a full redeploy.
const SyncRoutesActionPrefix = "sync-routes:"

// DomainAuthProbeAction lets the server ask whether this agent applies basic auth to routes. An
// agent without it would write the same routes open.
const DomainAuthProbeAction = "domain-auth-probe"

// RateLimitProbeAction is the same for rate limits.
const RateLimitProbeAction = "rate-limit-probe"

type routeSyncPayload struct {
	ServiceName string   `json:"serviceName"`
	Domains     []string `json:"domains"`
	TargetPort  int      `json:"targetPort"`
	// Upstream is set for a service outside Tako.
	Upstream        string `json:"upstream,omitempty"`
	EnableTLS       bool   `json:"enableTls"`
	MaintenanceMode bool   `json:"maintenanceMode,omitempty"`
	HealthCheckPath string `json:"healthCheckPath,omitempty"`
	// Routes is set for Compose services and replaces Domains/TargetPort.
	Routes []traefik.ComposeRoute `json:"routes,omitempty"`
	// PathRoutes are domains restricted to a path prefix, kept out of Domains.
	PathRoutes []traefik.PathRoute `json:"pathRoutes,omitempty"`
	// Hosts holds what single domains set apart from TargetPort and EnableTLS.
	Hosts     map[string]traefik.HostRoute `json:"hosts,omitempty"`
	Auth      traefik.DomainAuth           `json:"auth,omitempty"`
	RateLimit traefik.RateLimit            `json:"rateLimit,omitzero"`
}

// ownNetworks returns what an external service must not lead to. Behind NAT the public address is on
// no interface of the node, only in its settings.
func (d *Daemon) ownNetworks(ctx context.Context) ([]netip.Prefix, error) {
	// The master waits 15 seconds, and looking at the address takes up to 8 of them.
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	own, err := d.dockerCli.NodeNetworks(ctx)
	if err != nil {
		return nil, err
	}
	return append(own, settingsAddresses(d.cfg)...), nil
}

func settingsAddresses(cfg Config) []netip.Prefix {
	var out []netip.Prefix
	for _, address := range []string{cfg.PublicIP, cfg.IPAddress} {
		if ip, err := netip.ParseAddr(strings.TrimSpace(address)); err == nil {
			ip = ip.Unmap()
			out = append(out, netip.PrefixFrom(ip, ip.BitLen()))
		}
	}
	return out
}

// ApplyRouteSyncAction decodes a sync-routes action payload and writes or removes the
// service's Traefik dynamic YAML config directly on disk.
func ApplyRouteSyncAction(ctx context.Context, dockerCli *docker.Client, dynamicDir, containerID, action string) error {
	raw := strings.TrimPrefix(action, SyncRoutesActionPrefix)
	var payload routeSyncPayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return fmt.Errorf("invalid sync-routes payload: %w", err)
	}
	serviceName := strings.TrimSpace(payload.ServiceName)
	if serviceName == "" {
		serviceName = strings.TrimPrefix(strings.TrimPrefix(containerID, "/"), "tako-app-")
	}
	if serviceName == "" {
		return fmt.Errorf("sync-routes requires a serviceName")
	}

	if len(payload.Domains) == 0 && len(payload.Routes) == 0 && len(payload.PathRoutes) == 0 {
		return traefik.RemoveDynamicConfig(dynamicDir, serviceName)
	}

	targetPort := payload.TargetPort
	if targetPort <= 0 {
		targetPort = 80
	}

	containerHost := "tako-app-" + serviceName
	var containerHosts []string
	if dockerCli != nil {
		if containerHosts = dockerCli.LiveReplicas(ctx, serviceName); len(containerHosts) > 0 {
			containerHost = containerHosts[0]
		}
	}

	if len(payload.Routes) > 0 {
		return deploy.NewExecutor(dockerCli).RouteCompose(ctx, dynamicDir, serviceName, payload.Routes, payload.MaintenanceMode, payload.Auth, payload.RateLimit, containerHosts,
			func(_, msg string, _ bool) { log.Printf("[agent] %s: %s", serviceName, msg) })
	}

	cfg := traefik.RouteConfig{
		ServiceName:     serviceName,
		ConfigName:      serviceName,
		ContainerName:   containerHost,
		ContainerNames:  containerHosts,
		Domains:         payload.Domains,
		PathRoutes:      payload.PathRoutes,
		Hosts:           payload.Hosts,
		TargetPort:      targetPort,
		Upstream:        payload.Upstream,
		EnableTLS:       payload.EnableTLS,
		Network:         "tako-network",
		HealthCheckPath: payload.HealthCheckPath,
		MaintenanceMode: payload.MaintenanceMode,
		Auth:            payload.Auth,
		RateLimit:       payload.RateLimit,
	}
	if err := traefik.SyncPreviews(dynamicDir, serviceName, payload.Auth, payload.MaintenanceMode, payload.RateLimit); err != nil {
		return err
	}
	return traefik.WriteDynamicConfig(dynamicDir, cfg)
}

// Package orchestrator coordinates cluster-wide operations: node registrations,
// heartbeats, deployment pipelines, container actions, user auth sessions, and cron tasks.
package orchestrator

import (
	"context"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/pki"
	"gettako.dev/tako/internal/store/db"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Config specifies orchestrator timeouts and enrollment secret.
type Config struct {
	MasterEnrollToken string
	LivenessInterval  time.Duration
	LivenessTimeout   time.Duration
}

// Orchestrator manages cluster state, node heartbeats, agent streams,
// telemetry, deployment lifecycles, and retention pruning.
type Orchestrator struct {
	db        *sql.DB
	queries   *db.Queries
	bus       *events.Bus
	sessions  *SessionStore
	telemetry *TelemetryStore
	agents    *AgentRegistry
	retention *RetentionCleaner

	masterNodeID string
	pki          *pki.Authority
	caRotationMu sync.RWMutex

	deployQ       deployQueue
	deployTimeout time.Duration
	// deployCancelGrace is how long an agent gets to stop a deployment. Once Compose replaces
	// containers it finishes that first, for which the agent allows two minutes.
	deployCancelGrace time.Duration
	moveMu            sync.Mutex
	moveSlots         chan struct{}
	health            healthRecorder
	upstreams         upstreamChecks
	leavingMu         sync.Mutex
	leaving           map[string]map[string]int // node ID -> slug -> moves whose old containers are still there
	placeholderOn     atomic.Bool
	countryOf         atomic.Pointer[func(ip string) string]
	geo               atomic.Pointer[fuguGeo]
	onAgentConnect    atomic.Pointer[func(ctx context.Context, nodeID string)]
	placeholderSyncs  sync.Map // nodeID -> *placeholderSyncState
	traefikRestarts   sync.Map
	reconciler        deployReconciler
	fuguSyncs         sync.Map // nodeID -> *fuguSync
	fuguTests         fuguTests
	fuguRulesMu       sync.Mutex // held from reading the order of the rules to writing it
	takoPro           takoPro
	mailRoots         *x509.CertPool // for tests, nil for those of the system
}

// New initializes an Orchestrator with database, event bus, and session stores.
// The enrollToken argument is unused: agents authenticate with certificates, not shared secrets.
func New(database *sql.DB, bus *events.Bus, _ string, masterNodeID ...string) *Orchestrator {
	mid := "tako-master-01"
	if len(masterNodeID) > 0 && masterNodeID[0] != "" {
		mid = masterNodeID[0]
	}
	sessions := NewSessionStore(database)
	telemetry := NewTelemetryStore()
	o := &Orchestrator{
		db:                database,
		queries:           db.New(database),
		bus:               bus,
		masterNodeID:      mid,
		sessions:          sessions,
		telemetry:         telemetry,
		agents:            NewAgentRegistry(),
		deployTimeout:     15 * time.Minute,
		deployCancelGrace: 150 * time.Second,
		moveSlots:         make(chan struct{}, movesAtOnce),
		retention:         NewRetentionCleaner(database, sessions, telemetry),
	}

	return o
}

// RegisterUserSession tracks an active logged-in console user session by auth token.
func (o *Orchestrator) RegisterUserSession(token string, user db.User, meta ...SessionMeta) UserSession {
	return o.sessions.Register(token, user, meta...)
}

// Sessions returns the persistent session store behind the console login.
func (o *Orchestrator) Sessions() *SessionStore {
	return o.sessions
}

// GetUserSession retrieves user session metadata for an authenticated token.
func (o *Orchestrator) GetUserSession(token string) (UserSession, bool) {
	return o.sessions.Get(token)
}

// RevokeUserSession clears a user session on logout.
func (o *Orchestrator) RevokeUserSession(token string) {
	o.sessions.Revoke(token)
}

// RevokeOtherUserSessions clears all sessions for userID except keepToken.
func (o *Orchestrator) RevokeOtherUserSessions(userID, keepToken string) int {
	return o.sessions.RevokeOtherForUser(userID, keepToken)
}

// Queries returns the sqlc database queries interface.
func (o *Orchestrator) Queries() *db.Queries {
	return o.queries
}

// DB returns the underlying sql.DB connection pool.
func (o *Orchestrator) DB() *sql.DB {
	return o.db
}

// MasterNodeID returns the configured identity of the cluster leader/master node.
func (o *Orchestrator) MasterNodeID() string {
	if o.masterNodeID != "" {
		return o.masterNodeID
	}
	return "tako-master-01"
}

// EnsureMasterNode ensures the primary control plane node exists in the database.
func (o *Orchestrator) EnsureMasterNode(ctx context.Context, masterIP, publicIP string) error {
	masterID := o.MasterNodeID()
	if _, err := o.queries.GetNodeByID(ctx, masterID); err == nil {
		return nil
	}
	if masterIP == "" {
		masterIP = "127.0.0.1"
	}
	if publicIP == "" {
		publicIP = masterIP
	}
	_, err := o.queries.CreateNode(ctx, db.CreateNodeParams{
		ID:            masterID,
		Name:          masterID,
		IpAddress:     masterIP,
		PublicIp:      publicIP,
		Role:          "leader",
		Status:        "online",
		CpuTotalCores: 1,
		MemoryTotalMb: 1024,
		DiskTotalGb:   10,
		DockerVersion: "unknown",
		Os:            "Linux",
		KernelVersion: "",
	})
	if err != nil && !strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return err
	}
	_, _ = o.db.ExecContext(ctx, "UPDATE nodes SET last_heartbeat = CURRENT_TIMESTAMP WHERE id = ?", masterID)
	return nil
}

// Bus returns the central event bus for publishing SSE and audit events.
func (o *Orchestrator) Bus() *events.Bus {
	return o.bus
}

// RegisterAgentSession registers an active bi-directional task stream for a worker node.
func (o *Orchestrator) RegisterAgentSession(nodeID string, taskChan chan *takov1.MasterTask) *AgentSession {
	return o.agents.Register(nodeID, taskChan)
}

// EndAgentSession removes a session whose stream closed, unless the node has already reconnected.
func (o *Orchestrator) EndAgentSession(sess *AgentSession) {
	o.agents.End(sess)
}

// UnregisterAgentSession removes whatever session the node has.
func (o *Orchestrator) UnregisterAgentSession(nodeID string) {
	o.agents.Unregister(nodeID)
}

// GetAgentSession returns the active agent session for a given node ID, or nil if offline.
func (o *Orchestrator) GetAgentSession(nodeID string) *AgentSession {
	return o.agents.Get(nodeID)
}

// DispatchExec executes a terminal command inside a container on the host node via agent stream.
func (o *Orchestrator) DispatchExec(ctx context.Context, nodeID, containerID, cmd string) (string, int, error) {
	return o.agents.DispatchExec(ctx, nodeID, containerID, cmd)
}

// DispatchExecInput runs a command in a container that reads stdin, and waits at most timeout for it.
func (o *Orchestrator) DispatchExecInput(ctx context.Context, nodeID, containerID, cmd string, stdin []byte, timeout time.Duration) (string, int, error) {
	return o.agents.DispatchExecInput(ctx, nodeID, containerID, cmd, stdin, timeout)
}

// DispatchContainerLogs retrieves stdout/stderr logs from a container via agent stream.
func (o *Orchestrator) DispatchContainerLogs(ctx context.Context, nodeID, containerID string, tailLines int) (string, error) {
	return o.agents.DispatchContainerLogs(ctx, nodeID, containerID, tailLines)
}

// DispatchContainerAction sends start, stop, restart, or reboot commands to an agent.
func (o *Orchestrator) DispatchContainerAction(ctx context.Context, nodeID, containerID, action string) error {
	return o.agents.DispatchContainerAction(ctx, nodeID, containerID, action)
}

// DispatchContainerActionWithResult dispatches an agent action with a custom timeout and returns its response message.
func (o *Orchestrator) DispatchContainerActionWithResult(ctx context.Context, nodeID, containerID, action string, timeout time.Duration) (string, error) {
	return o.agents.DispatchContainerActionWithResult(ctx, nodeID, containerID, action, timeout)
}

// Heartbeat updates node metrics in database and broadcasts metrics via Event Bus.
func (o *Orchestrator) Heartbeat(ctx context.Context, req *takov1.HeartbeatRequest) (*takov1.HeartbeatResponse, error) {
	nodeID := req.GetNodeId()

	uptimeStr := formatUptime(req.GetUptimeSeconds())

	// Ensure node exists; auto-heal master node if missing
	node, err := o.queries.GetNodeByID(ctx, nodeID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			if nodeID == o.MasterNodeID() {
				_ = o.EnsureMasterNode(ctx, "127.0.0.1", "")
				node, _ = o.queries.GetNodeByID(ctx, nodeID)
			} else {
				return nil, status.Errorf(codes.NotFound, "node %s not found, re-registration required", nodeID)
			}
		} else {
			return nil, status.Errorf(codes.Internal, "database error: %v", err)
		}
	}

	err = o.queries.UpdateNodeHeartbeat(ctx, db.UpdateNodeHeartbeatParams{
		ID:            nodeID,
		Status:        "online",
		CpuPercent:    req.GetCpuPercent(),
		MemoryUsedMb:  req.GetMemoryUsedMb(),
		DiskUsedGb:    req.GetDiskUsedGb(),
		NetworkRxKbps: req.GetNetworkRxKbps(),
		NetworkTxKbps: req.GetNetworkTxKbps(),
		Uptime:        uptimeStr,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to update heartbeat: %v", err)
	}
	o.setIngressStatus(ctx, nodeID, req.GetIngressStatus())
	o.resolveNodeCountry(ctx, node)
	o.setAgentBuild(ctx, nodeID, req)
	o.reconcileInterruptedDeployments(ctx, nodeID, req)

	memTotal := int64(8192)
	diskTotal := int64(100)
	if node.MemoryTotalMb > 0 {
		memTotal = node.MemoryTotalMb
	}
	if node.DiskTotalGb > 0 {
		diskTotal = int64(node.DiskTotalGb)
	}

	_, _ = o.queries.RecordNodeMetric(ctx, db.RecordNodeMetricParams{
		NodeID:        nodeID,
		CpuPercent:    req.GetCpuPercent(),
		MemoryUsedMb:  req.GetMemoryUsedMb(),
		MemoryTotalMb: memTotal,
		DiskUsedGb:    int64(req.GetDiskUsedGb()),
		DiskTotalGb:   diskTotal,
		NetworkRxKbps: req.GetNetworkRxKbps(),
		NetworkTxKbps: req.GetNetworkTxKbps(),
	})

	req.Containers = o.takeFuguUsage(nodeID, req.GetContainers())

	// Process container-level real-time telemetry from agent
	containersPayload := make([]map[string]any, 0, len(req.GetContainers()))
	reportingIDs := make(map[string]bool)
	reportingSlugs := make(map[string]bool)
	var reportingNames []string
	o.telemetry.recordContainerSamples(nodeID, req.GetContainers())
	if len(req.GetContainers()) > 0 {
		for _, c := range req.GetContainers() {
			slug := strings.TrimSpace(c.GetServiceSlug())
			if slug == "" {
				if cands := extractSlugCandidatesFromContainerName(c.GetName()); len(cands) > 0 {
					slug = cands[len(cands)-1]
				}
			}
			reportingNames = append(reportingNames, c.GetName())
			reportingIDs[c.GetServiceId()] = true
			// Without a service label the agent's slug is a guess from the name, and a wrong guess
			// can match another service; such containers are matched by name instead.
			if c.GetServiceId() != "" {
				reportingSlugs[slug] = true
			}
			containersPayload = append(containersPayload, map[string]any{
				"service_id":      c.GetServiceId(),
				"service_slug":    slug,
				"name":            c.GetName(),
				"cpu_percent":     c.GetCpuPercent(),
				"memory_used_mb":  c.GetMemoryUsedMb(),
				"memory_limit_mb": c.GetMemoryLimitMb(),
				"network_rx_kbps": c.GetNetworkRxKbps(),
				"network_tx_kbps": c.GetNetworkTxKbps(),
			})
		}
	}

	o.recoverServicesWithLiveContainers(ctx, nodeID, reportingIDs, reportingSlugs, reportingNames)
	o.recordContainerEvents(ctx, nodeID, req.GetContainerEvents())
	if err := o.recordFugu(ctx, nodeID, req); err != nil {
		return nil, status.Errorf(codes.Internal, "failed to store the log of Fugu: %v", err) // the agent sends it again
	}
	if err := o.noteFuguHealth(ctx, nodeID); err != nil {
		log.Printf("[orchestrator] could not note the health of Fugu on %s: %v", nodeID, err)
	}

	o.bus.Publish(events.Event{
		Type: events.EventNodeMetrics,
		Payload: map[string]any{
			"node_id":         nodeID,
			"cpu_percent":     req.GetCpuPercent(),
			"memory_used_mb":  req.GetMemoryUsedMb(),
			"disk_used_gb":    req.GetDiskUsedGb(),
			"network_rx_kbps": req.GetNetworkRxKbps(),
			"network_tx_kbps": req.GetNetworkTxKbps(),
			"timestamp":       req.GetTimestamp(),
			"containers":      containersPayload,
		},
	})

	return &takov1.HeartbeatResponse{
		Acknowledged: true,
		Timestamp:    time.Now().Unix(),
	}, nil
}

// GetLatestServiceTelemetry returns the most recently recorded telemetry sample for a service.
//
// A sample older than TelemetryFreshness is not returned: a service whose container is gone must
// not keep showing the numbers of its last sample as if they were current.
func (o *Orchestrator) GetLatestServiceTelemetry(serviceID, serviceSlug string) (ServiceTelemetryPoint, bool) {
	pt, ok := o.telemetry.GetLatest(serviceID, serviceSlug)
	if !ok || time.Since(pt.Timestamp) > TelemetryFreshness {
		return ServiceTelemetryPoint{}, false
	}
	return pt, true
}

// GetServiceContainerRuntimes returns restart and last-exit details of each container of a service
// that is still reporting.
func (o *Orchestrator) GetServiceContainerRuntimes(serviceID, serviceSlug string) []ContainerRuntime {
	return o.telemetry.GetContainerRuntimes(serviceID, serviceSlug)
}

// TelemetryFreshness is how old a sample may be and still count as current. Agents report every
// few seconds, so this allows for missed heartbeats without keeping a dead container's numbers.
const TelemetryFreshness = 90 * time.Second

// GetServiceTelemetryHistory returns historical recorded telemetry points for a service.
func (o *Orchestrator) GetServiceTelemetryHistory(serviceID, serviceSlug string) []ServiceTelemetryPoint {
	return o.telemetry.GetHistory(serviceID, serviceSlug)
}

// StartLivenessWatcher monitors inactive nodes and transitions them to 'offline' if timeout exceeds threshold.
func (o *Orchestrator) StartLivenessWatcher(ctx context.Context, interval time.Duration, timeoutSec int) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	if timeoutSec < 0 {
		timeoutSec = 15
	}

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				timeoutParam := sql.NullString{String: fmt.Sprintf("+%d", timeoutSec), Valid: true}
				timedOutNodes, err := o.queries.MarkInactiveNodesOffline(ctx, timeoutParam)
				if err != nil {
					log.Printf("[orchestrator] liveness check error: %v", err)
					continue
				}

				// The session stays: it ends with its stream, and gRPC closes the stream of a dead node.
				for _, node := range timedOutNodes {
					log.Printf("[orchestrator] node %s (%s) marked offline due to inactivity (>%ds)", node.ID, node.Name, timeoutSec)
					o.bus.Publish(events.Event{
						Type: events.EventNodeStatusChanged,
						Payload: map[string]any{
							"node_id": node.ID,
							"status":  "offline",
							"name":    node.Name,
						},
					})

					// Mark all active services hosted on this node as unhealthy
					impacted, err := o.queries.MarkServicesUnhealthyByNode(ctx, node.ID)
					if err == nil {
						for _, srv := range impacted {
							log.Printf("[orchestrator] service %s (%s) marked unhealthy because host node %s went offline", srv.Name, srv.ID, node.ID)
							o.bus.Publish(events.Event{
								Type: events.EventServiceUpdated,
								Payload: map[string]any{
									"service_id": srv.ID,
									"project_id": srv.ProjectID,
									"node_id":    node.ID,
									"name":       srv.Name,
									"slug":       srv.Slug,
									"status":     "unhealthy",
								},
							})
						}
					}
				}

				// Reconcile any services on already offline nodes (e.g. at startup or after external state changes)
				impactedOffline, err := o.queries.MarkServicesUnhealthyForOfflineNodes(ctx)
				if err == nil && len(impactedOffline) > 0 {
					for _, srv := range impactedOffline {
						log.Printf("[orchestrator] service %s (%s) reconciled to unhealthy because host node %s is offline", srv.Name, srv.ID, srv.NodeID)
						o.bus.Publish(events.Event{
							Type: events.EventServiceUpdated,
							Payload: map[string]any{
								"service_id": srv.ID,
								"project_id": srv.ProjectID,
								"node_id":    srv.NodeID,
								"name":       srv.Name,
								"slug":       srv.Slug,
								"status":     "unhealthy",
							},
						})
					}
				}
			}
		}
	}()
}

// StartRetentionCleaner periodically cleans up old non-live deployments and audit logs.
func (o *Orchestrator) StartRetentionCleaner(ctx context.Context, interval time.Duration, retentionDays int) {
	o.retention.Start(ctx, interval, retentionDays)
}

// RunRetentionCleanup performs a single cleanup pass on deployments and audit logs older than retentionDays.
func (o *Orchestrator) RunRetentionCleanup(ctx context.Context, retentionDays int) {
	o.retention.Prune(ctx, retentionDays)
}

// formatUptime converts uptime in seconds into human-readable duration strings (e.g. "3d 4h 12m").
func formatUptime(seconds int64) string {
	if seconds <= 0 {
		return "0s"
	}
	days := seconds / 86400
	hours := (seconds % 86400) / 3600
	minutes := (seconds % 3600) / 60
	remSec := seconds % 60

	if days > 0 {
		if hours > 0 {
			return fmt.Sprintf("%dd %dh %dm", days, hours, minutes)
		}
		return fmt.Sprintf("%dd %dm", days, minutes)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, minutes)
	}
	if minutes > 0 {
		return fmt.Sprintf("%dm %ds", minutes, remSec)
	}
	return fmt.Sprintf("%ds", remSec)
}

// servicesOwningContainers returns the ids of the services on nodeID that the named containers
// belong to, by the longest-slug-prefix rule.
func (o *Orchestrator) servicesOwningContainers(ctx context.Context, nodeID string, names []string) map[string]bool {
	owned := map[string]bool{}
	if len(names) == 0 {
		return owned
	}
	rows, err := o.db.QueryContext(ctx, `SELECT id, slug FROM services WHERE node_id = ?`, nodeID)
	if err != nil {
		return owned
	}
	defer rows.Close()
	slugByID := map[string]string{}
	for rows.Next() {
		var id, slug string
		if rows.Scan(&id, &slug) == nil && slug != "" {
			slugByID[id] = strings.ToLower(slug)
		}
	}
	for _, name := range names {
		clean := normalizeTelemetryKey(name)
		if !strings.HasPrefix(clean, "tako-app-") {
			continue
		}
		rest := strings.TrimPrefix(clean, "tako-app-")
		bestID, bestLen := "", 0
		for id, slug := range slugByID {
			if (rest == slug || strings.HasPrefix(rest, slug+"-")) && len(slug) > bestLen {
				bestID, bestLen = id, len(slug)
			}
		}
		if bestID != "" {
			owned[bestID] = true
		}
	}
	return owned
}

// recoverServicesWithLiveContainers flips services back to healthy once their node is online again
// and a running container for them is reporting telemetry. Services only become 'unhealthy' when
// their host node went offline, so a live container is the evidence that the outage is over.
//
// The agent's slug for a container is a guess from its name, and wrong for Compose containers
// (tako-app-<slug>-<service>-1), which carry no service labels. So the container names are matched
// here too: a container belongs to the service on the node with the longest slug that is a prefix
// of its name, which keeps "app" from claiming the containers of "app-v2".
func (o *Orchestrator) recoverServicesWithLiveContainers(ctx context.Context, nodeID string, ids, slugs map[string]bool, containerNames []string) {
	if len(ids) == 0 && len(slugs) == 0 && len(containerNames) == 0 {
		return
	}
	for id := range o.servicesOwningContainers(ctx, nodeID, containerNames) {
		ids[id] = true
	}
	rows, err := o.db.QueryContext(ctx, `SELECT id, project_id, name, slug FROM services WHERE node_id = ? AND status = 'unhealthy'`, nodeID)
	if err != nil {
		return
	}
	type svc struct{ id, projectID, name, slug string }
	var recovered []svc
	for rows.Next() {
		var s svc
		if rows.Scan(&s.id, &s.projectID, &s.name, &s.slug) == nil && (ids[s.id] || slugs[s.slug]) {
			recovered = append(recovered, s)
		}
	}
	_ = rows.Close()
	for _, s := range recovered {
		if err := o.queries.UpdateServiceStatus(ctx, db.UpdateServiceStatusParams{ID: s.id, Status: "healthy"}); err != nil {
			continue
		}
		log.Printf("[orchestrator] service %s (%s) recovered: node %s is online and its container is running", s.name, s.id, nodeID)
		o.bus.Publish(events.Event{
			Type: events.EventServiceUpdated,
			Payload: map[string]any{
				"service_id": s.id, "project_id": s.projectID, "node_id": nodeID,
				"name": s.name, "slug": s.slug, "status": "healthy",
			},
		})
	}
}

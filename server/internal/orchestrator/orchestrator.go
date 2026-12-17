// Package orchestrator coordinates cluster-wide operations: node registrations,
// heartbeats, deployment pipelines, container actions, user auth sessions, and cron tasks.
package orchestrator

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"gettako.dev/tako/internal/events"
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
	db          *sql.DB
	queries     *db.Queries
	bus         *events.Bus
	enrollToken string

	sessions  *SessionStore
	telemetry *TelemetryStore
	agents    *AgentRegistry
	retention *RetentionCleaner

	masterNodeID string

	nodeTokensMu sync.RWMutex
	nodeTokens   map[string]string

	deployQ deployQueue
}

// New initializes an Orchestrator with database, event bus, and session stores.
func New(database *sql.DB, bus *events.Bus, enrollToken string, masterNodeID ...string) *Orchestrator {
	mid := "tako-master-01"
	if len(masterNodeID) > 0 && masterNodeID[0] != "" {
		mid = masterNodeID[0]
	}
	sessions := NewSessionStore()
	telemetry := NewTelemetryStore()
	o := &Orchestrator{
		db:           database,
		queries:      db.New(database),
		bus:          bus,
		enrollToken:  enrollToken,
		masterNodeID: mid,
		sessions:     sessions,
		telemetry:    telemetry,
		agents:       NewAgentRegistry(),
		retention:    NewRetentionCleaner(database, sessions, telemetry),
		nodeTokens:   make(map[string]string),
	}

	// Restore known node auth tokens from database on startup so restarts don't drop agent sessions
	if database != nil {
		if rows, err := database.Query("SELECT id, enroll_token FROM nodes WHERE enroll_token != ''"); err == nil {
			defer rows.Close()
			for rows.Next() {
				var nID, token string
				if err := rows.Scan(&nID, &token); err == nil && token != "" {
					o.nodeTokens[token] = nID
				}
			}
		}
	}

	return o
}

// RegisterUserSession tracks an active logged-in console user session by auth token.
func (o *Orchestrator) RegisterUserSession(token string, user db.User) UserSession {
	return o.sessions.Register(token, user)
}

// GetUserSession retrieves user session metadata for an authenticated token.
func (o *Orchestrator) GetUserSession(token string) (UserSession, bool) {
	return o.sessions.Get(token)
}

// RevokeUserSession clears a user session on logout.
func (o *Orchestrator) RevokeUserSession(token string) {
	o.sessions.Revoke(token)
}

// RevokeOtherUserSessions clears all in-memory sessions for userID except keepToken.
func (o *Orchestrator) RevokeOtherUserSessions(userID, keepToken string) int {
	return o.sessions.RevokeOtherForUser(userID, keepToken)
}

// RegisterNodeAuthToken maps an agent authentication token to its node ID.
func (o *Orchestrator) RegisterNodeAuthToken(token, nodeID string) {
	o.nodeTokensMu.Lock()
	defer o.nodeTokensMu.Unlock()
	if o.nodeTokens == nil {
		o.nodeTokens = make(map[string]string)
	}
	o.nodeTokens[token] = nodeID
}

// RevokeNodeAuthToken removes all authentication tokens associated with nodeID.
func (o *Orchestrator) RevokeNodeAuthToken(nodeID string) {
	o.nodeTokensMu.Lock()
	defer o.nodeTokensMu.Unlock()
	for token, id := range o.nodeTokens {
		if id == nodeID {
			delete(o.nodeTokens, token)
		}
	}
}

// ValidateNodeAuthToken checks if a bearer token corresponds to an active enrolled agent.
func (o *Orchestrator) ValidateNodeAuthToken(token string) (string, bool) {
	o.nodeTokensMu.RLock()
	if o.nodeTokens != nil {
		if nodeID, ok := o.nodeTokens[token]; ok {
			o.nodeTokensMu.RUnlock()
			return nodeID, true
		}
	}
	o.nodeTokensMu.RUnlock()

	// Fallback to database check in case token was saved or memory cleared
	if o.db != nil {
		var nodeID string
		err := o.db.QueryRow("SELECT id FROM nodes WHERE enroll_token = ?", token).Scan(&nodeID)
		if err == nil && nodeID != "" {
			o.RegisterNodeAuthToken(token, nodeID)
			return nodeID, true
		}
	}

	return "", false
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
		EnrollToken:   o.enrollToken,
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

// UnregisterAgentSession unregisters an agent session when gRPC stream disconnects.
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

// DispatchExecStream executes a terminal command streaming output chunks in real time.
func (o *Orchestrator) DispatchExecStream(ctx context.Context, nodeID, containerID, cmd string, onChunk func(chunk string)) (int, error) {
	return o.agents.DispatchExecStream(ctx, nodeID, containerID, cmd, onChunk)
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

const enrollTokenTimeFormat = "2006-01-02 15:04:05.000000000"

func hashEnrollToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// IssueEnrollToken generates a cryptographically random single-use enrollment token,
// persists its SHA-256 hash in SQLite with the given TTL, and returns the plaintext token.
func (o *Orchestrator) IssueEnrollToken(ctx context.Context, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	token := randomHex(24)
	if o.db != nil {
		expiresAt := time.Now().UTC().Add(ttl).Format(enrollTokenTimeFormat)
		if _, err := o.db.ExecContext(ctx,
			`INSERT INTO enrollment_tokens (token_hash, expires_at) VALUES (?, ?)`,
			hashEnrollToken(token), expiresAt,
		); err != nil {
			return "", fmt.Errorf("failed to persist enrollment token: %w", err)
		}
	}
	return token, nil
}

// GenerateEnrollToken creates and persists a single-use enrollment token valid for 24 hours.
func (o *Orchestrator) GenerateEnrollToken() string {
	token, err := o.IssueEnrollToken(context.Background(), 24*time.Hour)
	if err != nil {
		return randomHex(24)
	}
	return token
}

func (o *Orchestrator) consumeEnrollToken(ctx context.Context, token string) (bool, error) {
	if token == "" || o.db == nil {
		return false, nil
	}
	now := time.Now().UTC().Format(enrollTokenTimeFormat)
	res, err := o.db.ExecContext(ctx,
		`UPDATE enrollment_tokens SET used_at = ? WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?`,
		now, hashEnrollToken(token), now,
	)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// RegisterNode handles node registration handshake and persists node record.
func (o *Orchestrator) RegisterNode(ctx context.Context, req *takov1.RegisterNodeRequest) (*takov1.RegisterNodeResponse, error) {
	reqToken := req.GetEnrollToken()
	authorized := false
	if o.enrollToken != "" && reqToken == o.enrollToken {
		authorized = true
	} else if reqToken != "" {
		consumed, err := o.consumeEnrollToken(ctx, reqToken)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to verify enrollment token: %v", err)
		}
		authorized = consumed
	} else if o.enrollToken == "" {
		authorized = true
	}
	if !authorized {
		return nil, status.Error(codes.PermissionDenied, "invalid enrollment token")
	}

	nodeID := req.GetNodeId()
	if nodeID == "" {
		nodeID = req.GetName()
	}

	role := req.GetRole()
	isMasterNode := nodeID == o.MasterNodeID() || req.GetName() == o.MasterNodeID()
	if role == "leader" && !isMasterNode {
		return nil, status.Error(codes.PermissionDenied, "cannot register node with leader role")
	}
	if isMasterNode {
		role = "leader"
	} else if role == "" {
		role = "worker"
	}

	// Check if node exists
	existing, err := o.queries.GetNodeByID(ctx, nodeID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, status.Errorf(codes.Internal, "database error: %v", err)
	}

	if errors.Is(err, sql.ErrNoRows) {
		_, err = o.queries.CreateNode(ctx, db.CreateNodeParams{
			ID:            nodeID,
			Name:          req.GetName(),
			IpAddress:     req.GetIpAddress(),
			PublicIp:      req.GetPublicIp(),
			Role:          role,
			Status:        "online",
			CpuTotalCores: int64(req.GetCpuTotalCores()),
			MemoryTotalMb: req.GetMemoryTotalMb(),
			DiskTotalGb:   req.GetDiskTotalGb(),
			DockerVersion: req.GetDockerVersion(),
			Os:            req.GetOs(),
			KernelVersion: req.GetKernelVersion(),
			EnrollToken:   req.GetEnrollToken(),
		})
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to insert node: %v", err)
		}
		_, _ = o.db.ExecContext(ctx, "UPDATE nodes SET last_heartbeat = CURRENT_TIMESTAMP WHERE id = ?", nodeID)
	} else {
		// Existing node re-registering: update metadata, status and heartbeat
		_, _ = o.db.ExecContext(ctx, `UPDATE nodes SET
			name = ?,
			ip_address = ?,
			public_ip = ?,
			role = ?,
			status = 'online',
			cpu_total_cores = ?,
			memory_total_mb = ?,
			disk_total_gb = ?,
			docker_version = ?,
			os = ?,
			kernel_version = ?,
			last_heartbeat = CURRENT_TIMESTAMP,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = ?`,
			req.GetName(),
			req.GetIpAddress(),
			req.GetPublicIp(),
			role,
			int64(req.GetCpuTotalCores()),
			req.GetMemoryTotalMb(),
			req.GetDiskTotalGb(),
			req.GetDockerVersion(),
			req.GetOs(),
			req.GetKernelVersion(),
			existing.ID,
		)
	}

	authToken := fmt.Sprintf("tako-agent-%s-%s", nodeID, randomHex(16))
	o.RegisterNodeAuthToken(authToken, nodeID)
	_, _ = o.db.ExecContext(ctx, "UPDATE nodes SET enroll_token = ?, status = 'online', last_heartbeat = CURRENT_TIMESTAMP WHERE id = ?", authToken, nodeID)
	registeredAt := time.Now().UTC().Format(time.RFC3339)

	o.bus.Publish(events.Event{
		Type: events.EventNodeStatusChanged,
		Payload: map[string]any{
			"node_id": nodeID,
			"status":  "online",
			"name":    req.GetName(),
		},
	})

	return &takov1.RegisterNodeResponse{
		NodeId:       nodeID,
		Status:       "registered",
		RegisteredAt: registeredAt,
		AuthToken:    authToken,
	}, nil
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

	// Process container-level real-time telemetry from agent
	containersPayload := make([]map[string]any, 0, len(req.GetContainers()))
	if len(req.GetContainers()) > 0 {
		o.telemetry.RecordContainerSamples(req.GetContainers())
		for _, c := range req.GetContainers() {
			slug := strings.TrimSpace(c.GetServiceSlug())
			if slug == "" {
				if cands := extractSlugCandidatesFromContainerName(c.GetName()); len(cands) > 0 {
					slug = cands[len(cands)-1]
				}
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
func (o *Orchestrator) GetLatestServiceTelemetry(serviceID, serviceSlug string) (ServiceTelemetryPoint, bool) {
	return o.telemetry.GetLatest(serviceID, serviceSlug)
}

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

				for _, node := range timedOutNodes {
					o.UnregisterAgentSession(node.ID)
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

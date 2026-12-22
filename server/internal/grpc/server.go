// Package grpc provides the Tako master gRPC server implementation for agent communications,
// including registration, heartbeat metric updates, and bidirectional task streaming.
package grpc

import (
	"context"
	"crypto/tls"
	"strings"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/status"
)

// ServerConfig configures the gRPC listener. TLSConfig is mandatory: there is no plaintext mode.
type ServerConfig struct {
	TLSConfig    *tls.Config
	Orchestrator *orchestrator.Orchestrator
	MasterNodeID string
}

// AgentHandler implements takov1.AgentServiceServer for enrollment, agent handshakes,
// telemetry ingestion, and dispatching execution tasks.
type AgentHandler struct {
	takov1.UnimplementedAgentServiceServer
	orchestrator *orchestrator.Orchestrator
	masterNodeID string
}

// Enroll exchanges a one-time enrollment token and CSR for a node certificate.
func (h *AgentHandler) Enroll(ctx context.Context, req *takov1.EnrollRequest) (*takov1.CertificateResponse, error) {
	if h.orchestrator == nil {
		return nil, status.Error(codes.Unavailable, "orchestrator not configured")
	}
	return h.orchestrator.EnrollNode(ctx, req)
}

// RenewCertificate issues a fresh certificate to the node authenticated by the current one.
func (h *AgentHandler) RenewCertificate(ctx context.Context, req *takov1.RenewCertificateRequest) (*takov1.CertificateResponse, error) {
	if h.orchestrator == nil {
		return nil, status.Error(codes.Unavailable, "orchestrator not configured")
	}
	nodeID, _ := ctx.Value(nodeAuthKey{}).(string)
	return h.orchestrator.RenewNodeCertificate(ctx, nodeID, req.GetCsrPem())
}

// RegisterNode refreshes metadata for the node identified by its certificate.
func (h *AgentHandler) RegisterNode(ctx context.Context, req *takov1.RegisterNodeRequest) (*takov1.RegisterNodeResponse, error) {
	nodeID, _ := ctx.Value(nodeAuthKey{}).(string)
	if h.orchestrator != nil {
		return h.orchestrator.RegisterNode(ctx, nodeID, req)
	}
	return &takov1.RegisterNodeResponse{
		NodeId:       nodeID,
		Status:       "registered",
		RegisteredAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// Heartbeat handles incoming metrics from worker nodes and persists them to SQLite.
func (h *AgentHandler) Heartbeat(ctx context.Context, req *takov1.HeartbeatRequest) (*takov1.HeartbeatResponse, error) {
	callerNode, _ := ctx.Value(nodeAuthKey{}).(string)
	if callerNode != req.GetNodeId() {
		return nil, status.Errorf(codes.PermissionDenied, "authenticated node %s cannot send heartbeat for %s", callerNode, req.GetNodeId())
	}
	if h.orchestrator != nil {
		return h.orchestrator.Heartbeat(ctx, req)
	}
	return &takov1.HeartbeatResponse{
		Acknowledged: true,
		Timestamp:    time.Now().Unix(),
	}, nil
}

// StreamTasks establishes a persistent duplex communication channel with an agent
// to dispatch deployments, terminal commands, and receive execution log chunks.
func (h *AgentHandler) StreamTasks(stream takov1.AgentService_StreamTasksServer) error {
	taskChan := make(chan *takov1.MasterTask, 16)
	var sess *orchestrator.AgentSession
	nodeID := ""

	// Read initial message from agent to learn node ID
	firstMsg, err := stream.Recv()
	if err != nil {
		return err
	}
	nodeID = firstMsg.GetNodeId()
	if nodeID == "" {
		nodeID = "unknown"
	}

	callerNode, _ := stream.Context().Value(nodeAuthKey{}).(string)
	if callerNode != nodeID {
		return status.Errorf(codes.PermissionDenied, "authenticated node %s cannot claim session for %s", callerNode, nodeID)
	}

	if h.orchestrator != nil {
		sess = h.orchestrator.RegisterAgentSession(nodeID, taskChan)
		defer h.orchestrator.EndAgentSession(sess)
		// A node that reconnects, or comes back after a restart, gets its placeholder routes
		// brought up to date.
		h.orchestrator.RequestPlaceholderSync(nodeID)
		go h.orchestrator.ResendPendingRoutes(context.WithoutCancel(stream.Context()), nodeID)
	}

	ctx := stream.Context()
	errChan := make(chan error, 2)

	// Outbound tasks to agent
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case task, ok := <-taskChan:
				if !ok {
					return
				}
				if err := stream.Send(task); err != nil {
					errChan <- err
					return
				}
			}
		}
	}()

	// Inbound task results from agent
	go func() {
		for {
			res, err := stream.Recv()
			if err != nil {
				errChan <- err
				return
			}
			if sess != nil {
				sess.HandleResult(res)
			}
		}
	}()

	var revoked <-chan struct{}
	if sess != nil {
		revoked = sess.Revoked()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-revoked:
		return status.Error(codes.Unauthenticated, "node certificate revoked")
	case err := <-errChan:
		return err
	}
}

// NewServer initializes and configures a gRPC server with authentication and service stubs.
func NewServer(cfg ServerConfig) *grpc.Server {
	mid := cfg.MasterNodeID
	if mid == "" && cfg.Orchestrator != nil {
		mid = cfg.Orchestrator.MasterNodeID()
	}
	agentHandler := &AgentHandler{
		orchestrator: cfg.Orchestrator,
		masterNodeID: mid,
	}

	opts := []grpc.ServerOption{
		grpc.Creds(credentials.NewTLS(cfg.TLSConfig)),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             5 * time.Second,
			PermitWithoutStream: true,
		}),
		grpc.KeepaliveParams(keepalive.ServerParameters{
			MaxConnectionIdle: 15 * time.Minute,
			Time:              30 * time.Second,
			Timeout:           5 * time.Second,
		}),
		grpc.UnaryInterceptor(AuthInterceptor(cfg.Orchestrator)),
		grpc.StreamInterceptor(StreamAuthInterceptor(cfg.Orchestrator)),
	}

	srv := grpc.NewServer(opts...)

	takov1.RegisterAgentServiceServer(srv, agentHandler)
	takov1.RegisterDeploymentServiceServer(srv, &takov1.UnimplementedDeploymentServiceServer{})
	takov1.RegisterContainerServiceServer(srv, &ContainerHandler{orchestrator: cfg.Orchestrator})

	return srv
}

// ContainerHandler implements takov1.ContainerServiceServer for executing commands
// and streaming container logs via the orchestrator.
type ContainerHandler struct {
	takov1.UnimplementedContainerServiceServer
	orchestrator *orchestrator.Orchestrator
}

// resolveNodeID dynamically determines which worker or leader node hosts the given container.
func (h *ContainerHandler) resolveNodeID(ctx context.Context, containerID string) string {
	if h.orchestrator == nil {
		return ""
	}
	clean := strings.TrimPrefix(containerID, "/")
	slug := clean
	var candidateSlug string
	if strings.HasPrefix(clean, "tako-app-") {
		slug = strings.TrimPrefix(clean, "tako-app-")
		if idx := strings.LastIndex(slug, "-"); idx > 0 {
			candidateSlug = slug[:idx]
		}
	}
	if srvs, err := h.orchestrator.Queries().ListAllServices(ctx); err == nil {
		for _, s := range srvs {
			if (s.Slug == slug || s.Slug == candidateSlug || s.ID == containerID) && s.NodeID != "" {
				return s.NodeID
			}
		}
	}
	return ""
}

// ExecCommand runs a command inside a specified container on a worker node.
func (h *ContainerHandler) ExecCommand(ctx context.Context, req *takov1.ExecCommandRequest) (*takov1.ExecCommandResponse, error) {
	if h.orchestrator == nil {
		return &takov1.ExecCommandResponse{ExitCode: 1, Error: "orchestrator not configured"}, nil
	}
	nodeID := h.resolveNodeID(ctx, req.GetContainerId())
	if nodeID == "" {
		return &takov1.ExecCommandResponse{ExitCode: 1, Error: "target container or host node not found"}, nil
	}
	out, code, err := h.orchestrator.DispatchExec(ctx, nodeID, req.GetContainerId(), req.GetCommand())
	errStr := ""
	if err != nil {
		errStr = err.Error()
	}
	return &takov1.ExecCommandResponse{
		ExitCode: int32(code),
		Output:   out,
		Error:    errStr,
	}, nil
}

// GetContainerLogs retrieves recent log lines from a container on a worker node.
func (h *ContainerHandler) GetContainerLogs(ctx context.Context, req *takov1.GetContainerLogsRequest) (*takov1.ContainerLogsResponse, error) {
	if h.orchestrator == nil {
		return &takov1.ContainerLogsResponse{Error: "orchestrator not configured"}, nil
	}
	tail := int(req.GetTailLines())
	if tail <= 0 {
		tail = 100
	}
	nodeID := h.resolveNodeID(ctx, req.GetContainerId())
	if nodeID == "" {
		return &takov1.ContainerLogsResponse{Error: "target container or host node not found"}, nil
	}
	logs, err := h.orchestrator.DispatchContainerLogs(ctx, nodeID, req.GetContainerId(), tail)
	errStr := ""
	if err != nil {
		errStr = err.Error()
	}
	return &takov1.ContainerLogsResponse{
		Logs:  logs,
		Error: errStr,
	}, nil
}

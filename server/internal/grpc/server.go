// Package grpc provides the Tako master gRPC server implementation for agent communications,
// including registration, heartbeat metric updates, and bidirectional task streaming.
package grpc

import (
	"context"
	"crypto/tls"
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
	return h.orchestrator.RenewNodeCertificate(ctx, nodeID, req.GetCsrPem(), req.GetNextCaFingerprint())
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
		response, err := h.orchestrator.Heartbeat(ctx, req)
		if err == nil && h.orchestrator.PKI() != nil {
			response.CurrentCaFingerprint, response.NextCaFingerprint = h.orchestrator.PKI().RotationFingerprints()
		}
		return response, err
	}
	return &takov1.HeartbeatResponse{
		Acknowledged: true,
		Timestamp:    time.Now().Unix(),
	}, nil
}

func (h *AgentHandler) CheckMaintenanceBypass(ctx context.Context, req *takov1.MaintenanceBypassRequest) (*takov1.MaintenanceBypassResponse, error) {
	node, _ := ctx.Value(nodeAuthKey{}).(string)
	if node == "" || h.orchestrator == nil {
		return nil, status.Error(codes.Unavailable, "maintenance access is unavailable")
	}
	cookie, expires, err := h.orchestrator.CheckMaintenanceBypass(ctx, node, req.GetServiceSlug(), req.GetHost(), req.GetCredential(), req.GetRedeem())
	if err != nil {
		return nil, status.Error(codes.Unavailable, "maintenance access could not be checked")
	}
	return &takov1.MaintenanceBypassResponse{Cookie: cookie, ExpiresAt: expires}, nil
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
		h.orchestrator.RequestFuguSync(nodeID)
		h.orchestrator.AgentConnected(context.WithoutCancel(stream.Context()), nodeID)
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

	return srv
}

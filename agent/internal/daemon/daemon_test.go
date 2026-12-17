package daemon_test

import (
	"context"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gettako.dev/tako/agent/internal/daemon"
	"gettako.dev/tako/agent/internal/testpki"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

type recordingMasterServer struct {
	takov1.UnimplementedAgentServiceServer
	ca             *testpki.CA
	mu             sync.Mutex
	enrollTokens   []string
	registeredNode string
	heartbeatCount int
}

func (s *recordingMasterServer) Enroll(ctx context.Context, req *takov1.EnrollRequest) (*takov1.CertificateResponse, error) {
	s.mu.Lock()
	s.enrollTokens = append(s.enrollTokens, req.GetToken())
	s.mu.Unlock()
	if req.GetToken() != "token-test" {
		return nil, status.Error(codes.PermissionDenied, "invalid enrollment token")
	}
	now := time.Now()
	return &takov1.CertificateResponse{NodeId: "assigned-id", CertPem: s.ca.SignNode(req.GetCsrPem(), "assigned-id", now.Add(-5*time.Minute), now.Add(time.Hour))}, nil
}

func hasClientCert(ctx context.Context) bool {
	p, _ := peer.FromContext(ctx)
	info, ok := p.AuthInfo.(credentials.TLSInfo)
	return ok && len(info.State.PeerCertificates) > 0
}

func (s *recordingMasterServer) RegisterNode(ctx context.Context, req *takov1.RegisterNodeRequest) (*takov1.RegisterNodeResponse, error) {
	if !hasClientCert(ctx) {
		return nil, status.Error(codes.Unauthenticated, "client certificate required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.registeredNode = req.GetNodeId()
	return &takov1.RegisterNodeResponse{NodeId: req.GetNodeId(), Status: "registered"}, nil
}

func (s *recordingMasterServer) Heartbeat(ctx context.Context, req *takov1.HeartbeatRequest) (*takov1.HeartbeatResponse, error) {
	if !hasClientCert(ctx) {
		return nil, status.Error(codes.Unauthenticated, "client certificate required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.heartbeatCount++
	return &takov1.HeartbeatResponse{Acknowledged: true, Timestamp: time.Now().Unix()}, nil
}

func startMaster(t *testing.T) (*recordingMasterServer, string) {
	ca := testpki.New()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	srv := grpc.NewServer(grpc.Creds(credentials.NewTLS(ca.ServerTLS())))
	mock := &recordingMasterServer{ca: ca}
	takov1.RegisterAgentServiceServer(srv, mock)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	return mock, lis.Addr().String()
}

func TestEnrollmentFailsWithWrongPinOrToken(t *testing.T) {
	mock, addr := startMaster(t)
	for name, cfg := range map[string]daemon.Config{
		"wrong pin":   {EnrollToken: "token-test", CAFingerprint: testpki.New().Fingerprint},
		"wrong token": {EnrollToken: "nope", CAFingerprint: mock.ca.Fingerprint},
		"no token":    {CAFingerprint: mock.ca.Fingerprint},
		"no pin":      {EnrollToken: "token-test"},
	} {
		cfg.MasterURL, cfg.NodeName = addr, "w"
		cfg.StateFile = filepath.Join(t.TempDir(), "state.json")
		d, err := daemon.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := d.EnsureRegistered(ctx); err == nil {
			t.Errorf("%s: expected failure", name)
		}
		cancel()
	}
	mock.mu.Lock()
	defer mock.mu.Unlock()
	for _, tok := range mock.enrollTokens {
		if tok == "token-test" {
			// Only the "no pin"/"wrong pin" cases carry the good token, and neither may reach the master.
			t.Errorf("good token leaked to a master that failed pin verification")
		}
	}
}

func TestDaemonRegistrationAndHeartbeatLoop(t *testing.T) {
	mock, addr := startMaster(t)

	tmpDir := t.TempDir()
	stateFile := filepath.Join(tmpDir, "agent-state.json")

	d, err := daemon.New(daemon.Config{
		MasterURL:         addr,
		EnrollToken:       "token-test",
		CAFingerprint:     mock.ca.Fingerprint,
		NodeName:          "Test Worker",
		Role:              "worker",
		IPAddress:         "127.0.0.1",
		StateFile:         stateFile,
		HeartbeatInterval: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("daemon.New failed: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())

	errCh := make(chan error, 1)
	go func() {
		errCh <- d.Run(ctx)
	}()

	// Wait for at least 2 heartbeats
	assertTimeout := time.After(3 * time.Second)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()

	registered := false
	for !registered {
		select {
		case <-assertTimeout:
			t.Fatalf("timed out waiting for registration and heartbeats")
		case <-ticker.C:
			mock.mu.Lock()
			count := mock.heartbeatCount
			node := mock.registeredNode
			mock.mu.Unlock()

			if node == "assigned-id" && count >= 2 {
				registered = true
			}
		}
	}

	// A restarted agent reconnects from its stored certificate without spending another token.
	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Errorf("daemon Run returned unexpected error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("daemon failed to shut down in time")
	}
	d2, err := daemon.New(daemon.Config{MasterURL: addr, NodeName: "Test Worker", StateFile: stateFile, HeartbeatInterval: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if err := d2.EnsureRegistered(context.Background()); err != nil {
		t.Fatalf("restart without token: %v", err)
	}
	mock.mu.Lock()
	if len(mock.enrollTokens) != 1 {
		t.Errorf("expected exactly one enrollment, got %d", len(mock.enrollTokens))
	}
	mock.mu.Unlock()
}

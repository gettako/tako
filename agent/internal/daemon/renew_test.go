package daemon

import (
	"context"
	"crypto/x509"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/agent/internal/client"
	"gettako.dev/tako/agent/internal/testpki"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

func TestRenewDueAtTwoThirdsOfLifetime(t *testing.T) {
	start := time.Now()
	leaf := &x509.Certificate{NotBefore: start, NotAfter: start.Add(90 * 24 * time.Hour)}
	if renewDue(leaf, start.Add(59*24*time.Hour)) {
		t.Fatal("must not renew before 2/3 of lifetime")
	}
	if !renewDue(leaf, start.Add(61*24*time.Hour)) {
		t.Fatal("must renew after 2/3 of lifetime")
	}
}

type renewingMaster struct {
	takov1.UnimplementedAgentServiceServer
	ca *testpki.CA
}

func (m *renewingMaster) RenewCertificate(_ context.Context, req *takov1.RenewCertificateRequest) (*takov1.CertificateResponse, error) {
	now := time.Now()
	return &takov1.CertificateResponse{NodeId: "n1", CertPem: m.ca.SignNode(req.GetCsrPem(), "n1", now.Add(-time.Minute), now.Add(time.Hour))}, nil
}

// #438: the agent went on as if it had the new certificate, and did not try again.
func TestARenewalThatCannotBeStoredIsTriedAgain(t *testing.T) {
	ca := testpki.New()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer(grpc.Creds(credentials.NewTLS(ca.ServerTLS())))
	takov1.RegisterAgentServiceServer(srv, &renewingMaster{ca: ca})
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	keyPEM, csrPEM, err := client.NewKeyAndCSR("n1")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old := ca.SignNode(csrPEM, "n1", now.Add(-3*time.Hour), now.Add(time.Hour))
	pair, _, err := client.LoadKeyPair(old, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	cli, err := client.New(client.Config{ServerAddr: lis.Addr().String(), CAFingerprint: ca.Fingerprint})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cli.Close() })
	cli.SetCertificate(pair)

	dir := t.TempDir()
	blocked := filepath.Join(dir, "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d := &Daemon{grpcCli: cli, state: State{NodeID: "n1", CertPEM: old, KeyPEM: keyPEM}}
	d.cfg.StateFile = filepath.Join(blocked, "agent.json")
	if err := d.renewIfDue(context.Background()); err == nil {
		t.Fatal("expected the failed write to be reported")
	}
	if d.state.CertPEM != old {
		t.Fatal("the agent took over a certificate it could not store")
	}
	d.cfg.StateFile = filepath.Join(dir, "agent.json")
	if err := d.renewIfDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(d.cfg.StateFile)
	if err != nil || d.state.CertPEM == old || !strings.Contains(string(stored), "n1") {
		t.Fatalf("the second try did not store a new certificate: %s (%v)", stored, err)
	}
}

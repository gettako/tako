package grpc_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"path/filepath"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
	internalgrpc "gettako.dev/tako/internal/grpc"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/pki"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

type env struct {
	t     *testing.T
	orch  *orchestrator.Orchestrator
	ca    *pki.Authority
	addr  string
	roots *x509.CertPool
}

func newEnv(t *testing.T) *env {
	t.Helper()
	database, err := store.OpenDB(filepath.Join(t.TempDir(), "grpc.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := storetest.Migrate(database); err != nil {
		t.Fatal(err)
	}
	orch := orchestrator.New(database, events.NewBus(), "", "tako-master-01")
	ca, err := pki.Load(context.Background(), database, []string{"127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	orch.SetPKI(ca)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := internalgrpc.NewServer(internalgrpc.ServerConfig{TLSConfig: ca.ServerTLSConfig(), Orchestrator: orch})
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(ca.CAPEM())
	return &env{t: t, orch: orch, ca: ca, addr: lis.Addr().String(), roots: roots}
}

func (e *env) dial(cert *tls.Certificate) *grpc.ClientConn {
	e.t.Helper()
	cfg := &tls.Config{RootCAs: e.roots, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS13}
	if cert != nil {
		cfg.Certificates = []tls.Certificate{*cert}
	}
	conn, err := grpc.NewClient(e.addr, grpc.WithTransportCredentials(credentials.NewTLS(cfg)))
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func (e *env) token(boundTo string) string {
	e.t.Helper()
	tok, err := e.orch.IssueEnrollToken(context.Background(), time.Hour, boundTo)
	if err != nil {
		e.t.Fatal(err)
	}
	return tok
}

func csrFor(t *testing.T, cn string) (*tls.Certificate, string) {
	t.Helper()
	keyPEM, csrPEM := newKeyCSR(t, cn)
	return &tls.Certificate{PrivateKey: keyPEM}, csrPEM
}

func (e *env) enroll(token, name string) (*tls.Certificate, *takov1.CertificateResponse, error) {
	e.t.Helper()
	pair, csr := csrFor(e.t, name)
	resp, err := takov1.NewAgentServiceClient(e.dial(nil)).Enroll(context.Background(), &takov1.EnrollRequest{Token: token, CsrPem: csr, Name: name})
	if err != nil {
		return nil, nil, err
	}
	return withCert(e.t, pair, resp.GetCertPem()), resp, nil
}

func (e *env) mustEnroll(name string) (string, *tls.Certificate) {
	e.t.Helper()
	cert, resp, err := e.enroll(e.token(""), name)
	if err != nil {
		e.t.Fatalf("enroll %s: %v", name, err)
	}
	return resp.GetNodeId(), cert
}

func TestEnrollThenMTLSHeartbeat(t *testing.T) {
	e := newEnv(t)
	id, cert := e.mustEnroll("worker-1")
	ac := takov1.NewAgentServiceClient(e.dial(cert))
	ctx := context.Background()
	if _, err := ac.RegisterNode(ctx, &takov1.RegisterNodeRequest{Name: "worker-1", IpAddress: "10.0.0.2"}); err != nil {
		t.Fatalf("RegisterNode: %v", err)
	}
	if hb, err := ac.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: id}); err != nil || !hb.GetAcknowledged() {
		t.Fatalf("Heartbeat: %v", err)
	}
	// Identity comes from the certificate, not from the claimed node ID.
	if _, err := ac.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "tako-master-01"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("claiming another node must be denied, got %v", err)
	}
}

func TestPlaintextAndCertlessRefused(t *testing.T) {
	e := newEnv(t)
	plain, err := grpc.NewClient(e.addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := takov1.NewAgentServiceClient(plain).Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "x"}); err == nil {
		t.Fatal("plaintext connection must fail")
	}
	noCert := takov1.NewAgentServiceClient(e.dial(nil))
	if _, err := noCert.Heartbeat(context.Background(), &takov1.HeartbeatRequest{NodeId: "x"}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("heartbeat without client cert: %v", err)
	}
	if _, err := noCert.RegisterNode(context.Background(), &takov1.RegisterNodeRequest{NodeId: "x"}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("RegisterNode without client cert: %v", err)
	}
}

func TestEnrollmentTokenBypassAttempts(t *testing.T) {
	e := newEnv(t)
	expired, err := e.orch.IssueEnrollToken(context.Background(), time.Millisecond, "")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	used := e.token("")
	if _, _, err := e.enroll(used, "a"); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"empty":    "",
		"wrong":    "deadbeef",
		"reused":   used,
		"expired":  expired,
		"hash":     "",
		"prefixed": "Bearer " + e.token(""),
	}
	// Presenting the stored hash instead of the token must not work either.
	cases["hash"] = hashOf(t, e, e.token(""))
	for name, tok := range cases {
		if _, _, err := e.enroll(tok, "evil"); status.Code(err) != codes.PermissionDenied {
			t.Errorf("%s token: expected PermissionDenied, got %v", name, err)
		}
	}
	// A malformed CSR must not burn the token.
	tok := e.token("")
	if _, err := takov1.NewAgentServiceClient(e.dial(nil)).Enroll(context.Background(), &takov1.EnrollRequest{Token: tok, CsrPem: "junk", Name: "n"}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("junk CSR: %v", err)
	}
	if _, _, err := e.enroll(tok, "n"); err != nil {
		t.Errorf("token should still be valid after bad CSR: %v", err)
	}
}

// #448: the server knows two roles of a master, and refused only one of them.
func TestAPlainTokenOnlyEnrollsAWorker(t *testing.T) {
	e := newEnv(t)
	_, csr := csrFor(t, "boss")
	for role, want := range map[string]codes.Code{"leader": codes.PermissionDenied, "master": codes.PermissionDenied, "Leader": codes.PermissionDenied, "worker": codes.OK, "": codes.OK} {
		_, err := takov1.NewAgentServiceClient(e.dial(nil)).Enroll(context.Background(), &takov1.EnrollRequest{Token: e.token(""), CsrPem: csr, Name: "boss", Role: role})
		if status.Code(err) != want {
			t.Errorf("role %q: %v, want %v", role, err, want)
		}
	}
}

// #489: a worker that lost its state comes back under another name; the token decides which node it is.
func TestATokenForANodeBringsBackThatNode(t *testing.T) {
	e := newEnv(t)
	id, old := e.mustEnroll("worker")
	cert, resp, err := e.enroll(e.token(id), "new-hostname")
	if err != nil || resp.GetNodeId() != id {
		t.Fatalf("enrolled as %q, %v, want %q", resp.GetNodeId(), err, id)
	}
	beat := func(c *tls.Certificate) error {
		_, err := takov1.NewAgentServiceClient(e.dial(c)).Heartbeat(context.Background(), &takov1.HeartbeatRequest{NodeId: id})
		return err
	}
	if err := beat(cert); err != nil {
		t.Fatalf("the new certificate is refused: %v", err)
	}
	if err := beat(old); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("the certificate from before must be refused, got %v", err)
	}
}

func TestEnrollRateLimited(t *testing.T) {
	e := newEnv(t)
	var last error
	for i := 0; i < 15; i++ {
		_, _, last = e.enroll("nope", "x")
	}
	if status.Code(last) != codes.ResourceExhausted {
		t.Fatalf("expected rate limiting, got %v", last)
	}
}

func TestCertCannotImpersonateAnotherNode(t *testing.T) {
	e := newEnv(t)
	idA, _ := e.mustEnroll("node-a")
	// B's CSR claims A's name; identity is still server-assigned.
	certB, respB, err := e.enroll(e.token(""), "node-a")
	if err != nil {
		t.Fatal(err)
	}
	if respB.GetNodeId() == idA {
		t.Fatalf("second node was assigned the first node's ID %q", idA)
	}
	block, _ := pem.Decode([]byte(respB.GetCertPem()))
	leaf, _ := x509.ParseCertificate(block.Bytes)
	if got, _, _ := pki.NodeIdentity(leaf); got != respB.GetNodeId() {
		t.Fatalf("cert identity %q != assigned %q", got, respB.GetNodeId())
	}
	if len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth {
		t.Fatalf("node cert must be ClientAuth only: %v", leaf.ExtKeyUsage)
	}
	ac := takov1.NewAgentServiceClient(e.dial(certB))
	if _, err := ac.Heartbeat(context.Background(), &takov1.HeartbeatRequest{NodeId: idA}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("B heartbeating as A: %v", err)
	}
}

func TestForeignCAClientCertRejected(t *testing.T) {
	e := newEnv(t)
	other := newEnv(t)
	_, cert := other.mustEnroll("intruder")
	ac := takov1.NewAgentServiceClient(e.dial(cert))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := ac.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: "intruder"}); err == nil {
		t.Fatal("certificate from another CA must be rejected")
	}
}

func TestDeletedNodeRejectedAndStreamTerminated(t *testing.T) {
	e := newEnv(t)
	id, cert := e.mustEnroll("doomed")
	ac := takov1.NewAgentServiceClient(e.dial(cert))
	ctx := context.Background()
	stream, err := ac.StreamTasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(&takov1.AgentTaskResult{NodeId: id}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return e.orch.GetAgentSession(id) != nil })

	if err := e.orch.Queries().DeleteNode(ctx, id); err != nil {
		t.Fatal(err)
	}
	e.orch.RevokeNode(id)

	if _, err := stream.Recv(); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("live stream must end Unauthenticated, got %v", err)
	}
	if _, err := ac.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: id}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("deleted node heartbeat: %v", err)
	}
}

func TestRenewalSupersedesOldCertificate(t *testing.T) {
	e := newEnv(t)
	id, old := e.mustEnroll("renewer")
	ctx := context.Background()
	newPair, csr := csrFor(t, id)
	resp, err := takov1.NewAgentServiceClient(e.dial(old)).RenewCertificate(ctx, &takov1.RenewCertificateRequest{CsrPem: csr})
	if err != nil {
		t.Fatalf("renew: %v", err)
	}
	renewed := withCert(t, newPair, resp.GetCertPem())
	if _, err := takov1.NewAgentServiceClient(e.dial(renewed)).Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: id}); err != nil {
		t.Fatalf("renewed cert: %v", err)
	}
	if _, err := takov1.NewAgentServiceClient(e.dial(old)).Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: id}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("superseded cert must be rejected: %v", err)
	}
}

// #438: an answer that got lost, or a certificate the agent could not store, locked the node out.
func TestALostRenewalDoesNotLockTheNodeOut(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	id, old := e.mustEnroll("unlucky")
	renew := func(with *tls.Certificate) *tls.Certificate {
		t.Helper()
		pair, csr := csrFor(t, id)
		resp, err := takov1.NewAgentServiceClient(e.dial(with)).RenewCertificate(ctx, &takov1.RenewCertificateRequest{CsrPem: csr})
		if err != nil {
			t.Fatalf("renew: %v", err)
		}
		return withCert(t, pair, resp.GetCertPem())
	}
	beat := func(with *tls.Certificate) codes.Code {
		_, err := takov1.NewAgentServiceClient(e.dial(with)).Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: id})
		return status.Code(err)
	}
	lost := renew(old)
	if c := beat(old); c != codes.OK {
		t.Fatalf("the old certificate after a lost answer: %v", c)
	}
	lostAgain := renew(old)
	arrived := renew(old)
	if c := beat(arrived); c != codes.OK {
		t.Fatalf("the certificate that arrived: %v", c)
	}
	for name, cert := range map[string]*tls.Certificate{"old": old, "lost": lost, "lost again": lostAgain} {
		if c := beat(cert); c != codes.Unauthenticated {
			t.Errorf("%s certificate once the new one was seen: %v", name, c)
		}
	}

	// The node can renew again, and enrolling it anew ends both of its certificates at once.
	next := renew(arrived)
	if _, _, err := e.enroll(e.token(id), "unlucky"); err != nil {
		t.Fatal(err)
	}
	for name, cert := range map[string]*tls.Certificate{"previous": arrived, "unseen": next} {
		if c := beat(cert); c != codes.Unauthenticated {
			t.Errorf("%s certificate after enrolling anew: %v", name, c)
		}
	}

	doomedID, doomed := e.mustEnroll("doomed")
	id = doomedID
	renew(doomed)
	if err := e.orch.Queries().DeleteNode(ctx, doomedID); err != nil {
		t.Fatal(err)
	}
	if c := beat(doomed); c != codes.Unauthenticated {
		t.Errorf("a deleted node after a lost answer: %v", c)
	}
}

func TestRestartedMasterKeepsCA(t *testing.T) {
	e := newEnv(t)
	again, err := pki.Load(context.Background(), e.orch.DB(), []string{"127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if again.Fingerprint() != e.ca.Fingerprint() {
		t.Fatal("CA changed across restart")
	}
}

func TestCARotationWaitsForAnOfflineAgentAndKeepsInstallationIdentity(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	oldRoot := e.ca.Fingerprint()
	installation := bytes.Clone(e.ca.InstallationPublicKey())
	first, firstOld := e.mustEnroll("first")
	offline, offlineOld := e.mustEnroll("offline")
	oldToken := e.token("")
	if err := e.orch.StageCARotation(ctx); err != nil {
		t.Fatal(err)
	}
	current, next := e.ca.RotationFingerprints()
	if current != oldRoot || next == "" || next == current {
		t.Fatal("expected a separate root while the master keeps serving its current certificate")
	}
	reloaded, err := pki.Load(ctx, e.orch.DB(), []string{"127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if a, b := reloaded.RotationFingerprints(); a != current || b != next {
		t.Fatal("pending rotation did not survive restart")
	}
	enrollInNext := func(id string, old *tls.Certificate) (*tls.Certificate, string) {
		t.Helper()
		agent := takov1.NewAgentServiceClient(e.dial(old))
		hb, err := agent.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: id})
		if err != nil || hb.GetNextCaFingerprint() != next {
			t.Fatalf("%s did not see pending rotation: %v", id, err)
		}
		pair, csr := csrFor(t, id)
		renewed, err := agent.RenewCertificate(ctx, &takov1.RenewCertificateRequest{CsrPem: csr, NextCaFingerprint: next})
		if err != nil {
			t.Fatal(err)
		}
		return withCert(t, pair, renewed.GetCertPem()), renewed.GetCaPem()
	}
	firstNew, nextPEM := enrollInNext(first, firstOld)
	if _, err := takov1.NewAgentServiceClient(e.dial(firstNew)).Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: first}); err != nil {
		t.Fatal(err)
	}
	if err := e.orch.FinalizeCARotation(ctx); !errors.Is(err, orchestrator.ErrCANodesPending) {
		t.Fatalf("finalized with an offline worker: %v", err)
	}
	offlineNew, _ := enrollInNext(offline, offlineOld)
	if err := e.orch.FinalizeCARotation(ctx); !errors.Is(err, orchestrator.ErrCANodesPending) {
		t.Fatalf("finalized before the renewed worker reconnected: %v", err)
	}
	if _, err := takov1.NewAgentServiceClient(e.dial(offlineNew)).Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: offline}); err != nil {
		t.Fatal(err)
	}
	if err := e.orch.FinalizeCARotation(ctx); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(installation, e.ca.InstallationPublicKey()) {
		t.Fatal("rotation changed the installation identity")
	}
	if _, err := takov1.NewAgentServiceClient(e.dial(firstNew)).Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: first}); err == nil {
		t.Fatal("the master still presents the retired CA")
	}
	e.roots = x509.NewCertPool()
	if !e.roots.AppendCertsFromPEM([]byte(nextPEM)) {
		t.Fatal("renewal did not return the new CA")
	}
	for id, cert := range map[string]*tls.Certificate{first: firstNew, offline: offlineNew} {
		hb, err := takov1.NewAgentServiceClient(e.dial(cert)).Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: id})
		if err != nil || hb.GetCurrentCaFingerprint() != next || hb.GetNextCaFingerprint() != "" {
			t.Fatalf("%s did not reconnect after rotation: %v", id, err)
		}
	}
	if _, _, err := e.enroll(oldToken, "stale-install"); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("an install token issued under the old CA still works: %v", err)
	}
}

// #415: a node certificate must not open the containers of another node, while the master's own
// path to that node keeps working.
func TestContainerServiceNotReachableByAgents(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	victimID, victimCert := e.mustEnroll("victim")
	_, snoopCert := e.mustEnroll("snoop")

	project, err := e.orch.Queries().CreateProject(ctx, db.CreateProjectParams{ID: "prj", Name: "p", Slug: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.orch.CreateService(ctx, orchestrator.CreateServiceParams{
		ProjectID: project.ID, NodeID: victimID, Name: "shop", Slug: "shop", Type: "app", Image: "nginx", Replicas: 1,
	}); err != nil {
		t.Fatal(err)
	}

	stream, err := takov1.NewAgentServiceClient(e.dial(victimCert)).StreamTasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(&takov1.AgentTaskResult{NodeId: victimID}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return e.orch.GetAgentSession(victimID) != nil })
	tasks := make(chan *takov1.MasterTask, 8)
	go func() {
		for {
			task, err := stream.Recv()
			if err != nil {
				return
			}
			tasks <- task
		}
	}()

	snoop := takov1.NewContainerServiceClient(e.dial(snoopCert))
	// Without the gate the request reaches the victim and waits for its answer.
	snoopCtx, cancelSnoop := context.WithTimeout(ctx, 3*time.Second)
	defer cancelSnoop()
	if _, err := snoop.ExecCommand(snoopCtx, &takov1.ExecCommandRequest{ContainerId: "tako-app-shop", Command: "env"}); status.Code(err) != codes.Unimplemented {
		t.Fatalf("exec on another node: %v", err)
	}
	if _, err := snoop.GetContainerLogs(snoopCtx, &takov1.GetContainerLogsRequest{ContainerId: "tako-app-shop"}); status.Code(err) != codes.Unimplemented {
		t.Fatalf("logs of another node: %v", err)
	}

	// The first exec the victim sees is the master's, so nothing of the snoop got through.
	masterCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	go func() { _, _, _ = e.orch.DispatchExec(masterCtx, victimID, "tako-app-shop", "from-master") }()
	for {
		select {
		case task := <-tasks:
			exec := task.GetExec()
			if exec == nil {
				continue // placeholder syncs also use the stream
			}
			if exec.GetCommand() != "from-master" {
				t.Fatalf("the victim was asked to run %q", exec.GetCommand())
			}
			return
		case <-masterCtx.Done():
			t.Fatal("the master's own exec did not reach the node")
		}
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatal("condition not met in time")
}

// #247: the handler of the old stream ends after the agent has reconnected.
func TestReconnectedAgentOutlivesItsOldStream(t *testing.T) {
	e := newEnv(t)
	id, cert := e.mustEnroll("flaky")
	ac := takov1.NewAgentServiceClient(e.dial(cert))
	open := func() (func(), *orchestrator.AgentSession) {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		before := e.orch.GetAgentSession(id)
		stream, err := ac.StreamTasks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := stream.Send(&takov1.AgentTaskResult{NodeId: id}); err != nil {
			t.Fatal(err)
		}
		waitFor(t, func() bool { return e.orch.GetAgentSession(id) != before })
		return cancel, e.orch.GetAgentSession(id)
	}
	closeOld, _ := open()
	closeNew, current := open()
	closeOld()
	time.Sleep(200 * time.Millisecond)
	if e.orch.GetAgentSession(id) != current {
		t.Fatal("the old stream took the new session with it")
	}
	closeNew()
	waitFor(t, func() bool { return e.orch.GetAgentSession(id) == nil })
}

// #720: after the master was down, an agent can open its stream before its first heartbeat. The
// watcher then saw an old heartbeat and dropped the session, while the agent kept the stream open
// and had no reason to connect again.
func TestALateHeartbeatDoesNotEndTheSession(t *testing.T) {
	e := newEnv(t)
	id, cert := e.mustEnroll("returning")
	ac := takov1.NewAgentServiceClient(e.dial(cert))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	nodeIs := func(status string) bool {
		node, err := e.orch.Queries().GetNodeByID(ctx, id)
		return err == nil && node.Status == status
	}
	if _, err := ac.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: id}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.orch.DB().Exec(`UPDATE nodes SET last_heartbeat = datetime('now', '-5 minutes') WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	stream, err := ac.StreamTasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(&takov1.AgentTaskResult{NodeId: id}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return e.orch.GetAgentSession(id) != nil })

	e.orch.StartLivenessWatcher(ctx, 10*time.Millisecond, 15)
	waitFor(t, func() bool { return nodeIs("offline") })
	if _, err := ac.Heartbeat(ctx, &takov1.HeartbeatRequest{NodeId: id}); err != nil {
		t.Fatal(err)
	}
	if !nodeIs("online") || e.orch.GetAgentSession(id) == nil {
		t.Fatal("the node is online and its stream is open, but the master has no session for it")
	}
}

package orchestrator_test

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/pki"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/storetest"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// An upgraded master already has its node row (no certificate). The bootstrap token must enroll
// exactly that node and nothing else, and the CA it ships must match the pinned fingerprint.
func TestWriteBootstrapEnrollsExistingMasterNode(t *testing.T) {
	database, err := store.OpenDB(filepath.Join(t.TempDir(), "boot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := storetest.Migrate(database); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	orch := orchestrator.New(database, events.NewBus(), "", "tako-master-01")
	if err := orch.EnsureMasterNode(ctx, "10.0.0.1", "203.0.113.1"); err != nil { // pre-mTLS row, no cert
		t.Fatal(err)
	}
	ca, err := pki.Load(ctx, database, []string{"127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	orch.SetPKI(ca)

	dir := filepath.Join(t.TempDir(), ".tako-bootstrap")
	if err := orch.WriteBootstrap(ctx, dir); err != nil {
		t.Fatal(err)
	}
	caPEM, err := os.ReadFile(filepath.Join(dir, "ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(caPEM)
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(cert.Raw); hex.EncodeToString(sum[:]) != ca.Fingerprint() {
		t.Fatal("bootstrap CA does not match the master's fingerprint")
	}
	if st, _ := os.Stat(filepath.Join(dir, "enroll-token")); st.Mode().Perm() != 0o600 {
		t.Fatalf("token file must be 0600, got %v", st.Mode().Perm())
	}
	tokenBytes, _ := os.ReadFile(filepath.Join(dir, "enroll-token"))
	token := strings.TrimSpace(string(tokenBytes))

	_, csr := newCSR(t)
	resp, err := orch.EnrollNode(ctx, &takov1.EnrollRequest{Token: token, CsrPem: csr, Name: "whatever", Role: "leader"})
	if err != nil {
		t.Fatalf("bootstrap enrollment: %v", err)
	}
	if resp.GetNodeId() != "tako-master-01" {
		t.Fatalf("bootstrap token must enroll the master node, got %q", resp.GetNodeId())
	}
	if !orch.VerifyNodeCert(ctx, "tako-master-01", serialOf(t, resp.GetCertPem())) {
		t.Fatal("issued certificate must be the master's current one")
	}
	if _, err := orch.EnrollNode(ctx, &takov1.EnrollRequest{Token: token, CsrPem: csr, Name: "again"}); err == nil {
		t.Fatal("bootstrap token must be single use")
	}
}

package orchestrator_test

import (
	"context"
	"testing"

	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func nodeName(t *testing.T, id string, q func(string) (string, error)) string {
	t.Helper()
	name, err := q(id)
	if err != nil {
		t.Fatal(err)
	}
	return name
}

// An operator-set display name must survive the agent registering again, while the other
// metadata still refreshes.
func TestRegisterNodeKeepsOperatorSetName(t *testing.T) {
	orch, _, cleanup := setupTestOrchestrator(t)
	defer cleanup()
	ctx := context.Background()
	get := func(id string) (string, error) {
		var name, ip string
		err := orch.DB().QueryRowContext(ctx, `SELECT name, ip_address FROM nodes WHERE id = ?`, id).Scan(&name, &ip)
		return name + "|" + ip, err
	}

	req := &takov1.RegisterNodeRequest{NodeId: "w9", Name: "w9", IpAddress: "10.0.0.9", Role: "worker"}
	if _, err := testutil.RegisterNode(orch, ctx, req); err != nil {
		t.Fatal(err)
	}

	// Still named after its id: registration may fill in the reported hostname.
	req.Name = "vps-host"
	if _, err := testutil.RegisterNode(orch, ctx, req); err != nil {
		t.Fatal(err)
	}
	if got := nodeName(t, "w9", get); got != "vps-host|10.0.0.9" {
		t.Fatalf("name before rename = %q, want hostname filled in", got)
	}

	// The operator renames it; the next registration reports the agent's id again.
	if _, err := orch.DB().ExecContext(ctx, `UPDATE nodes SET name = 'Singapore edge' WHERE id = 'w9'`); err != nil {
		t.Fatal(err)
	}
	req.Name = "w9"
	req.IpAddress = "10.0.0.10"
	if _, err := testutil.RegisterNode(orch, ctx, req); err != nil {
		t.Fatal(err)
	}
	if got := nodeName(t, "w9", get); got != "Singapore edge|10.0.0.10" {
		t.Fatalf("after re-register = %q, want name kept and ip refreshed", got)
	}

	// A node with an empty name is never given an empty one back.
	req.Name = ""
	if _, err := testutil.RegisterNode(orch, ctx, req); err != nil {
		t.Fatal(err)
	}
	if got := nodeName(t, "w9", get); got != "Singapore edge|10.0.0.10" {
		t.Fatalf("after empty name = %q", got)
	}
}

// The hostname the agent reports is kept apart from the name, so a renamed node still shows it (#400).
func TestRegisterNodeKeepsTheHostnameApart(t *testing.T) {
	orch, _, cleanup := setupTestOrchestrator(t)
	defer cleanup()
	ctx := context.Background()
	get := func(id string) (string, error) {
		var name, hostname string
		err := orch.DB().QueryRowContext(ctx, `SELECT name, hostname FROM nodes WHERE id = ?`, id).Scan(&name, &hostname)
		return name + "|" + hostname, err
	}

	req := &takov1.RegisterNodeRequest{NodeId: "w8", Name: "w8", IpAddress: "10.0.0.8", Role: "worker"}
	if _, err := testutil.RegisterNode(orch, ctx, req); err != nil {
		t.Fatal(err)
	}
	if got := nodeName(t, "w8", get); got != "w8|" {
		t.Fatalf("an id is not a hostname: %q", got)
	}
	req.Name = "sby.example.test"
	if _, err := testutil.RegisterNode(orch, ctx, req); err != nil {
		t.Fatal(err)
	}
	if _, err := orch.DB().ExecContext(ctx, `UPDATE nodes SET name = 'UKPBJ - SBY' WHERE id = 'w8'`); err != nil {
		t.Fatal(err)
	}
	req.Name = "sby2.example.test"
	if _, err := testutil.RegisterNode(orch, ctx, req); err != nil {
		t.Fatal(err)
	}
	if got := nodeName(t, "w8", get); got != "UKPBJ - SBY|sby2.example.test" {
		t.Fatalf("got %q, want the name kept and the hostname refreshed", got)
	}
	req.Name = ""
	if _, err := testutil.RegisterNode(orch, ctx, req); err != nil {
		t.Fatal(err)
	}
	if got := nodeName(t, "w8", get); got != "UKPBJ - SBY|sby2.example.test" {
		t.Fatalf("an empty report cleared the hostname: %q", got)
	}
}

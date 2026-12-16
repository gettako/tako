package orchestrator_test

import (
	"context"
	"testing"
	"time"
)

func TestDeployStatus_PreviousLiveBecomesSuperseded(t *testing.T) {
	orch, _, svcID, cleanup := setupRaceService(t, 10*time.Millisecond)
	defer cleanup()
	ctx := context.Background()

	a, _ := orch.TriggerDeployWithParams(ctx, svcID, "main", "9c7028d")
	waitStatus(t, orch, a.ID, "live")
	b, _ := orch.TriggerDeployWithParams(ctx, svcID, "main", "8643699")
	waitStatus(t, orch, b.ID, "live")
	waitStatus(t, orch, a.ID, "superseded")

	// rollback to a superseded deployment is still allowed and supersedes b
	r, err := orch.RollbackDeployment(ctx, a.ID)
	if err != nil {
		t.Fatalf("rollback to superseded deployment: %v", err)
	}
	waitStatus(t, orch, r.ID, "live")
	waitStatus(t, orch, b.ID, "superseded")
	var live int
	_ = orch.DB().QueryRow("SELECT COUNT(*) FROM deployments WHERE service_id=? AND status='live'", svcID).Scan(&live)
	if live != 1 {
		t.Fatalf("exactly one live deployment expected, got %d", live)
	}
}

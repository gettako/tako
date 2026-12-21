package orchestrator_test

import (
	"context"
	"testing"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/testutil"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func countryOfTest(ip string) string {
	switch ip {
	case "203.0.113.10":
		return "id"
	case "198.51.100.7":
		return "SG"
	}
	return ""
}

func geoBeat(t *testing.T, orch *orchestrator.Orchestrator, id string) {
	t.Helper()
	if _, err := orch.Heartbeat(context.Background(), &takov1.HeartbeatRequest{NodeId: id}); err != nil {
		t.Fatal(err)
	}
}

func TestNodeCountryFollowsThePublicIPUntilTheUserPlacesTheNode(t *testing.T) {
	orch, ctx := newPlaceholderOrch(t)
	orch.SetCountryResolver(countryOfTest)
	_, _ = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "geo", Name: "geo", IpAddress: "10.0.0.5", PublicIp: "203.0.113.10"})

	country := func() (string, string) {
		n, _ := orch.Queries().GetNodeByID(ctx, "geo")
		return n.LocationCountry, n.LocationSource
	}
	geoBeat(t, orch, "geo")
	if c, s := country(); c != "ID" || s != "auto" {
		t.Fatalf("after first heartbeat: %q %q", c, s)
	}

	// The IP changes: an automatic node follows it.
	_, _ = orch.DB().ExecContext(ctx, "UPDATE nodes SET public_ip = '198.51.100.7' WHERE id = 'geo'")
	geoBeat(t, orch, "geo")
	if c, _ := country(); c != "SG" {
		t.Fatalf("after the IP changed: %q", c)
	}

	// A private or unknown address resolves to nothing; nothing is guessed.
	_, _ = orch.DB().ExecContext(ctx, "UPDATE nodes SET public_ip = '10.1.2.3' WHERE id = 'geo'")
	geoBeat(t, orch, "geo")
	if c, _ := country(); c != "" {
		t.Fatalf("a private address kept a country: %q", c)
	}

	// Placed by hand: automatic resolution never touches it again, even when the IP changes.
	_ = orch.Queries().UpdateNodeLocation(ctx, db.UpdateNodeLocationParams{ID: "geo", LocationCity: "Rack 3"})
	_, _ = orch.DB().ExecContext(ctx, "UPDATE nodes SET public_ip = '203.0.113.10' WHERE id = 'geo'")
	geoBeat(t, orch, "geo")
	if c, s := country(); c != "" || s != "manual" {
		t.Fatalf("a manual node was resolved: %q %q", c, s)
	}

	// Reset returns it to automatic and resolves again at once.
	_ = orch.Queries().ClearNodeLocation(ctx, "geo")
	orch.ResolveNodeCountryNow(ctx, "geo")
	if c, s := country(); c != "ID" || s != "auto" {
		t.Fatalf("after reset: %q %q", c, s)
	}
}

func TestNodeCountryWithoutADatabaseChangesNothing(t *testing.T) {
	orch, ctx := newPlaceholderOrch(t)
	_, _ = testutil.RegisterNode(orch, ctx, &takov1.RegisterNodeRequest{NodeId: "nodb", Name: "nodb", IpAddress: "10.0.0.6", PublicIp: "203.0.113.10"})
	_, _ = orch.DB().ExecContext(ctx, "UPDATE nodes SET location_country = 'ID' WHERE id = 'nodb'")
	geoBeat(t, orch, "nodb")
	if n, _ := orch.Queries().GetNodeByID(ctx, "nodb"); n.LocationCountry != "ID" {
		t.Fatalf("country was cleared without a database: %q", n.LocationCountry)
	}
}

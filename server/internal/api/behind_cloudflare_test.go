package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/orchestrator"
)

func (rig *accessLogRig) cloudflare(method, body string) (out BehindCloudflareResponse) {
	rig.t.Helper()
	w := rig.do(method, "/api/v1/traefik/cloudflare", body)
	if w.Code != http.StatusOK && w.Code != http.StatusAccepted {
		rig.t.Fatalf("%s = %d %s", method, w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		rig.t.Fatal(err)
	}
	return out
}

// setCloudflare returns the results by node once the change is through.
func (rig *accessLogRig) setCloudflare(on string) map[string]string {
	rig.t.Helper()
	got := rig.cloudflare(http.MethodPut, `{"enabled":`+on+`}`)
	for deadline := time.Now().Add(5 * time.Second); got.Applying; got = rig.cloudflare(http.MethodGet, "") {
		if time.Now().After(deadline) {
			rig.t.Fatalf("still applying: %+v", got)
		}
		time.Sleep(5 * time.Millisecond)
	}
	return cloudflareResults(got)
}

func cloudflareResults(got BehindCloudflareResponse) map[string]string {
	results := map[string]string{}
	for _, n := range got.Nodes {
		results[n.ID] = strings.TrimSuffix(n.Result+": "+n.Error, ": ")
	}
	return results
}

func (rig *accessLogRig) reloads() int {
	return strings.Count(strings.Join(rig.takeActions(), "\n"), "reload-traefik")
}

func newCloudflareRig(t *testing.T) (*accessLogRig, string) {
	rig := newAccessLogRig(t)
	static := "entryPoints:\n  web:\n    address: \":80\"\n  websecure:\n    address: \":443\"\naccessLog: {format: json}\n"
	if err := os.WriteFile(rig.master, []byte(static), 0o644); err != nil {
		t.Fatal(err)
	}
	rig.worker["traefik.yml"] = static
	return rig, static
}

func TestBehindCloudflareReachesEveryNodeAndGoesAgain(t *testing.T) {
	rig, static := newCloudflareRig(t)
	if got := rig.cloudflare(http.MethodGet, ""); got.Enabled || got.Applying || len(got.Nodes) != 0 {
		t.Fatalf("before a choice: %+v", got)
	}

	for id, result := range rig.setCloudflare("true") {
		if result != "done" {
			t.Errorf("%s: %s", id, result)
		}
	}
	master, worker := rig.files()
	for _, file := range []string{master, worker} {
		for _, network := range cloudflareNetworks() {
			if strings.Count(file, network) != 2 {
				t.Fatalf("%s is not at both entry points:\n%s", network, file)
			}
		}
	}
	if n := rig.reloads(); n != 2 {
		t.Errorf("%d restarts", n)
	}
	rig.setCloudflare("true")
	if n := rig.reloads(); n != 0 {
		t.Errorf("%d restarts without a change", n)
	}
	if got := rig.cloudflare(http.MethodGet, ""); !got.Enabled || got.Outdated {
		t.Errorf("on: %+v", got)
	}

	rig.setCloudflare("false")
	if master, worker := rig.files(); master != static || worker != static {
		t.Errorf("off left\n%s\n%s", master, worker)
	}
	if n := rig.reloads(); n != 2 {
		t.Errorf("%d restarts", n)
	}
}

func TestBehindCloudflareNamesTheNodeThatFailed(t *testing.T) {
	rig, _ := newCloudflareRig(t)
	rig.worker["traefik.yml"] = "entryPoints: {}\n"
	got := rig.setCloudflare("true")
	if got[rig.orch.MasterNodeID()] != "done" || !strings.HasPrefix(got["node-worker"], "failed: traefik.yml has no entry point web") {
		t.Fatalf("%v", got)
	}
}

// The file is written by then, so only the failure tells that Traefik still has to restart.
func TestBehindCloudflareRestartsAgainAfterAFailedRestart(t *testing.T) {
	rig, _ := newCloudflareRig(t)
	refuse := func(reason string) {
		rig.mu.Lock()
		defer rig.mu.Unlock()
		if delete(rig.refuse, "reload-traefik"); reason != "" {
			rig.refuse["reload-traefik"] = reason
		}
	}
	refuse("the agent went away")
	if got := rig.setCloudflare("true"); got["node-worker"] != "failed: the agent went away" {
		t.Fatalf("%v", got)
	}
	rig.reloads()
	refuse("")
	if got := rig.setCloudflare("true"); got["node-worker"] != "done" {
		t.Fatalf("%v", got)
	}
	if n := rig.reloads(); n != 2 {
		t.Errorf("%d restarts", n)
	}
}

func TestBehindCloudflareReachesANodeWhenItConnects(t *testing.T) {
	rig, static := newCloudflareRig(t)
	rig.orch.AgentConnected(context.Background(), "node-worker")
	time.Sleep(20 * time.Millisecond)
	if _, worker := rig.files(); worker != static {
		t.Fatalf("changed without a choice:\n%s", worker)
	}

	rig.orch.UnregisterAgentSession("node-worker")
	if got := rig.setCloudflare("true"); got["node-worker"] != "offline" {
		t.Fatalf("%v", got)
	}
	rig.connect("node-worker")
	rig.orch.AgentConnected(context.Background(), "node-worker")
	for deadline := time.Now().Add(5 * time.Second); cloudflareResults(rig.cloudflare(http.MethodGet, ""))["node-worker"] != "done"; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the node did not get the change")
		}
	}
	if _, worker := rig.files(); !strings.Contains(worker, "173.245.48.0/20") {
		t.Errorf("%s", worker)
	}
}

// Another list means another restart, so an update of Tako alone must not bring it.
func TestBehindCloudflareKeepsAnOldListUntilAskedTo(t *testing.T) {
	rig, _ := newCloudflareRig(t)
	if _, err := storeSetting(context.Background(), rig.orch.Queries(), orchestrator.CloudflareSettingKey, map[string]any{"networks": []string{"192.0.2.0/24"}}); err != nil {
		t.Fatal(err)
	}
	if got := rig.cloudflare(http.MethodGet, ""); !got.Enabled || !got.Outdated {
		t.Fatalf("%+v", got)
	}
	rig.setCloudflare("true")
	if got := rig.cloudflare(http.MethodGet, ""); got.Outdated {
		t.Fatalf("%+v", got)
	}
}

func TestDomainDNSKnowsCloudflare(t *testing.T) {
	previous := lookupDomainIPs
	t.Cleanup(func() { lookupDomainIPs = previous })
	for ip, want := range map[string]bool{"104.16.1.1": true, "2606:4700::1": true, "198.51.100.1": false} {
		lookupDomainIPs = func(context.Context, string) ([]net.IP, error) { return []net.IP{net.ParseIP(ip)}, nil }
		if got := checkDomainDNS(context.Background(), "a.example", "203.0.113.1"); got.Cloudflare != want {
			t.Errorf("%s: %+v", ip, got)
		}
	}
}

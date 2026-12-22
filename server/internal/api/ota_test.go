package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const otaTarget = "bbbbbbb1234567890"

type fakeHost struct {
	mu        sync.Mutex
	nodes     []otaNodeInfo
	dispatch  []string                         // "node:action"
	targets   []string                         // what each ota-update was told to update to
	status    map[string]string                // node -> the verdict its updater left
	preflight map[string]string                // node -> why its preflight fails
	onUpdate  func(h *fakeHost, nodeID string) // what a node does once told to update
}

func (h *fakeHost) Nodes(context.Context) ([]otaNodeInfo, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]otaNodeInfo(nil), h.nodes...), nil
}

func (h *fakeHost) Dispatch(_ context.Context, id, target, action string) (string, error) {
	h.mu.Lock()
	h.dispatch = append(h.dispatch, id+":"+action)
	if action == "ota-update" {
		h.targets = append(h.targets, target)
	}
	h.mu.Unlock()
	switch action {
	case "ota-preflight":
		if why := h.preflight[id]; why != "" {
			return "", errors.New(why)
		}
		return "", nil
	case "ota-status":
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.status[id], nil
	}
	if h.onUpdate != nil {
		h.onUpdate(h, id)
	}
	return "", nil
}

func (h *fakeHost) setCommit(id, commit string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.nodes {
		if h.nodes[i].ID == id {
			h.nodes[i].Commit = commit
		}
	}
}

func newHost() *fakeHost {
	return &fakeHost{nodes: []otaNodeInfo{
		{ID: "m", Name: "master", Master: true, Connected: true, Commit: "aaaaaaa1"},
		{ID: "w2", Name: "worker-b", Connected: true, Commit: "aaaaaaa1"},
		{ID: "w1", Name: "worker-a", Connected: true, Commit: "aaaaaaa1"},
	}}
}

func runOTA(t *testing.T, h *fakeHost, dir string, only ...string) *OTARun {
	t.Helper()
	c := newOTACoordinator(h, dir)
	c.poll, c.nodeWindow = time.Millisecond, 150*time.Millisecond
	if _, err := c.Start(context.Background(), otaTarget, "snap", "aaaaaaa1", only); err != nil {
		t.Fatal(err)
	}
	return waitRun(t, c)
}

func waitRun(t *testing.T, c *otaCoordinator) *OTARun {
	t.Helper()
	for i := 0; i < 500; i++ {
		if r := c.Current(); r != nil && r.State != "running" {
			return r
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("run did not finish: %+v", c.Current())
	return nil
}

func nodeState(r *OTARun, id string) string {
	for _, n := range r.Nodes {
		if n.NodeID == id {
			return n.State
		}
	}
	return ""
}

// The master updates last and only after its own updater reports done.
func TestOTAUpdatesWorkersInOrderThenMaster(t *testing.T) {
	dir := t.TempDir()
	h := newHost()
	h.onUpdate = func(h *fakeHost, id string) {
		if id == "m" {
			_ = os.WriteFile(filepath.Join(dir, "ota-status.json"), []byte(`{"target":"`+otaTarget+`","state":"done"}`), 0o644)
		}
		h.setCommit(id, otaTarget)
	}
	r := runOTA(t, h, dir)
	if r.State != "succeeded" {
		t.Fatalf("%+v", r)
	}
	want := []string{"w1:ota-update", "w2:ota-update", "m:ota-update"}
	for i, w := range want {
		if h.dispatch[i] != w {
			t.Fatalf("order %v, want %v", h.dispatch, want)
		}
	}
}

func TestOTAStopsAtTheFirstNodeThatDoesNotComeBack(t *testing.T) {
	h := newHost()
	h.onUpdate = func(h *fakeHost, id string) {
		if id != "w1" { // worker-a never reports the new build
			h.setCommit(id, otaTarget)
		}
	}
	r := runOTA(t, h, "")
	if r.State != "failed" || nodeState(r, "w1") != otaFailed {
		t.Fatalf("%+v", r)
	}
	if nodeState(r, "w2") != otaSkipped || nodeState(r, "m") != otaSkipped {
		t.Fatalf("nodes after the failure must be left alone: %+v", r.Nodes)
	}
	h.mu.Lock() // the node that timed out is still watched
	defer h.mu.Unlock()
	for _, d := range h.dispatch {
		if d != "w1:ota-update" && d != "w1:ota-status" { // reading its verdict is not touching it
			t.Fatalf("nothing but the failing node may be touched: %v", h.dispatch)
		}
	}
}

func TestOTAReportsAMasterRollback(t *testing.T) {
	dir := t.TempDir()
	h := newHost()
	h.onUpdate = func(h *fakeHost, id string) {
		if id == "m" {
			_ = os.WriteFile(filepath.Join(dir, "ota-status.json"), []byte(`{"target":"`+otaTarget+`","state":"rolled_back","message":"console did not become healthy"}`), 0o644)
			return
		}
		h.setCommit(id, otaTarget)
	}
	r := runOTA(t, h, dir)
	if r.State != "failed" || nodeState(r, "m") != otaRolledBack {
		t.Fatalf("%+v", r)
	}
}

// A worker that rolled itself back is reported at once, with the updater's log, not after the timeout.
func TestOTACarriesTheUpdaterLogOfAWorkerThatRolledBack(t *testing.T) {
	h := newHost()
	h.status = map[string]string{"w1": `{"target":"` + otaTarget + `","state":"rolled_back","message":"agent did not become healthy","log":"build ok\nrecreating agent"}`}
	h.onUpdate = func(h *fakeHost, id string) {}
	c := newOTACoordinator(h, "")
	c.poll, c.nodeWindow = time.Millisecond, time.Minute
	if _, err := c.Start(context.Background(), otaTarget, "", "aaaaaaa1", []string{"w1"}); err != nil {
		t.Fatal(err)
	}
	r := waitRun(t, c)
	n := r.Nodes[0]
	if r.State != "failed" || n.State != otaRolledBack || n.Log != "build ok\nrecreating agent" || n.Message != "agent did not become healthy" {
		t.Fatalf("%+v", r)
	}
}

// A start the agent refuses fails the node; there is no older update path to fall back on.
func TestOTAFailsWhenTheAgentCannotStartTheUpdate(t *testing.T) {
	h := newHost()
	h.preflight = nil
	c := newOTACoordinator(&refusingHost{h}, "")
	if _, err := c.Start(context.Background(), otaTarget, "", "aaaaaaa1", []string{"w1"}); err != nil {
		t.Fatal(err)
	}
	r := waitRun(t, c)
	if r.State != "failed" || r.Nodes[0].State != otaFailed {
		t.Fatalf("%+v", r)
	}
}

type refusingHost struct{ *fakeHost }

func (r *refusingHost) Dispatch(ctx context.Context, id, c, action string) (string, error) {
	if action == "ota-update" {
		return "", errors.New("unknown action")
	}
	return r.fakeHost.Dispatch(ctx, id, c, action)
}

func TestOTASkipsOfflineWorkersAndRefusesWithoutMaster(t *testing.T) {
	h := newHost()
	h.nodes[2].Connected = false // worker-a
	h.onUpdate = func(h *fakeHost, id string) { h.setCommit(id, otaTarget) }
	dir := t.TempDir()
	prev := h.onUpdate
	h.onUpdate = func(h *fakeHost, id string) {
		if id == "m" {
			_ = os.WriteFile(filepath.Join(dir, "ota-status.json"), []byte(`{"target":"`+otaTarget+`","state":"done"}`), 0o644)
		}
		prev(h, id)
	}
	r := runOTA(t, h, dir)
	if r.State != "succeeded" || nodeState(r, "w1") != otaSkipped {
		t.Fatalf("%+v", r)
	}

	h2 := newHost()
	h2.nodes[0].Connected = false
	c := newOTACoordinator(h2, "")
	if _, err := c.Start(context.Background(), otaTarget, "", "aaaaaaa1", nil); err == nil {
		t.Fatal("must refuse when the master agent is offline")
	}
}

func TestOTAResumesTheMasterStepAfterARestart(t *testing.T) {
	dir := t.TempDir()
	h := newHost()
	h.onUpdate = func(h *fakeHost, id string) { h.setCommit(id, otaTarget) }
	c := newOTACoordinator(h, dir)
	c.poll, c.nodeWindow = time.Millisecond, time.Second
	// The state the previous server process left: workers done, master updating.
	run := OTARun{ID: "ota-1", Target: otaTarget, State: "running", StartedAt: time.Now(), Nodes: []OTANode{
		{NodeID: "w1", Name: "worker-a", State: otaSucceeded},
		{NodeID: "m", Name: "master", Master: true, State: otaUpdating, StartedAt: time.Now()},
	}}
	b, _ := json.Marshal(run)
	_ = os.WriteFile(filepath.Join(dir, "ota-run.json"), b, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "ota-status.json"), []byte(`{"target":"`+otaTarget+`","state":"done"}`), 0o644)

	c.Resume(context.Background())
	if r := waitRun(t, c); r.State != "succeeded" || len(h.dispatch) != 0 {
		t.Fatalf("resume must not dispatch again: %+v %v", r, h.dispatch)
	}
}

func TestOTAResumeAfterAnUnrelatedRestartLeavesNodesAlone(t *testing.T) {
	dir := t.TempDir()
	c := newOTACoordinator(newHost(), dir)
	run := OTARun{ID: "ota-1", Target: otaTarget, State: "running", Nodes: []OTANode{{NodeID: "w1", State: otaUpdating}, {NodeID: "m", Master: true, State: otaPending}}}
	b, _ := json.Marshal(run)
	_ = os.WriteFile(filepath.Join(dir, "ota-run.json"), b, 0o644)
	c.Resume(context.Background())
	if r := c.Current(); r.State != "failed" {
		t.Fatalf("%+v", r)
	}
}

// #369
func TestOTARunHasNoEndWhileItRuns(t *testing.T) {
	run := OTARun{ID: "ota-1", State: "running", StartedAt: time.Now(), Nodes: []OTANode{{NodeID: "w1", State: otaPending}}}
	if b, _ := json.Marshal(run); strings.Contains(string(b), "0001-01-01") {
		t.Errorf("a time that has not come yet is sent: %s", b)
	}
	run.FinishedAt = time.Now()
	if b, _ := json.Marshal(run); !strings.Contains(string(b), "finishedAt") {
		t.Errorf("no end: %s", b)
	}
}

// Selecting one worker updates it alone: the master and the other worker are not even listed.
func TestOTAUpdatesOnlySelectedNodes(t *testing.T) {
	h := newHost()
	h.onUpdate = func(h *fakeHost, id string) { h.setCommit(id, otaTarget) }
	r := runOTA(t, h, "", "w2")
	if r.State != "succeeded" || len(r.Nodes) != 1 || r.Nodes[0].NodeID != "w2" {
		t.Fatalf("%+v", r)
	}
	if len(h.dispatch) != 1 || h.dispatch[0] != "w2:ota-update" {
		t.Fatalf("%v", h.dispatch)
	}
}

func TestOTARejectsUnknownSelection(t *testing.T) {
	c := newOTACoordinator(newHost(), "")
	if _, err := c.Start(context.Background(), otaTarget, "", "aaaaaaa1", []string{"nope"}); err == nil {
		t.Fatal("an unknown node must be refused")
	}
}

func TestOTAPreflightNamesEveryNodeThatCannotUpdate(t *testing.T) {
	h := newHost()
	h.preflight = map[string]string{"w2": "only 400 MB free under /var/lib/docker", "m": "cannot reach origin"}
	h.nodes[2].Connected = false // worker-a is offline and is not asked
	c := newOTACoordinator(h, "")
	got, err := c.Preflight(context.Background(), nil)
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
	if got[0].Name != "master" || got[1].Reason != "only 400 MB free under /var/lib/docker" {
		t.Fatalf("%+v", got)
	}
	for _, d := range h.dispatch {
		if d == "w1:ota-preflight" {
			t.Fatal("an offline node must not be asked")
		}
	}
	// Selecting only the healthy node passes.
	h.preflight = map[string]string{"w2": "disk"}
	if got, _ := c.Preflight(context.Background(), []string{"m"}); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

// lateHost is a cluster whose worker-a needs longer than the node window.
func lateHost() *fakeHost {
	h := newHost()
	h.status = map[string]string{}
	h.onUpdate = func(h *fakeHost, id string) {
		if id != "w1" {
			h.setCommit(id, otaTarget)
		}
	}
	return h
}

func (h *fakeHost) setStatus(id, status string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.status[id] = status
}

// Regression test for #266: a build that took longer than the window failed the whole update, although
// the node was still working on it.
func TestOTAWaitsForANodeThatShowsProgress(t *testing.T) {
	h := lateHost()
	c := newOTACoordinator(h, "")
	c.poll, c.nodeWindow = time.Millisecond, 150*time.Millisecond
	if _, err := c.Start(context.Background(), otaTarget, "", "aaaaaaa1", []string{"w1", "w2"}); err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		h.setStatus("w1", fmt.Sprintf(`{"target":"%s","state":"building","time":"%d"}`, otaTarget, i))
		time.Sleep(20 * time.Millisecond)
	}
	if r := c.Current(); r.State != "running" {
		t.Fatalf("a node that shows progress was given up: %+v", r)
	}
	h.setCommit("w1", otaTarget)
	if r := waitRun(t, c); r.State != "succeeded" {
		t.Fatalf("%+v", r)
	}
}

// Progress does not extend an update forever.
func TestOTAGivesUpAtTheLimit(t *testing.T) {
	h := lateHost()
	c := newOTACoordinator(h, "")
	c.poll, c.nodeWindow, c.nodeLimit = time.Millisecond, time.Minute, 100*time.Millisecond
	if _, err := c.Start(context.Background(), otaTarget, "", "aaaaaaa1", []string{"w1"}); err != nil {
		t.Fatal(err)
	}
	if r := waitRun(t, c); r.State != "failed" || !r.Nodes[0].TimedOut {
		t.Fatalf("%+v", r)
	}
}

// Regression test for #266: a node that finished after its deadline stayed failed, and the nodes
// behind it were never updated.
func TestOTAGoesOnAfterALateSuccess(t *testing.T) {
	dir := t.TempDir()
	h := lateHost()
	update := h.onUpdate
	h.onUpdate = func(h *fakeHost, id string) {
		if id == "m" {
			_ = os.WriteFile(filepath.Join(dir, "ota-status.json"), []byte(`{"target":"`+otaTarget+`","state":"done"}`), 0o644)
		}
		update(h, id)
	}
	c := newOTACoordinator(h, dir)
	c.poll, c.nodeWindow = time.Millisecond, 50*time.Millisecond
	if _, err := c.Start(context.Background(), otaTarget, "", "aaaaaaa1", nil); err != nil {
		t.Fatal(err)
	}
	if r := waitRun(t, c); r.State != "failed" || nodeState(r, "w2") != otaSkipped {
		t.Fatalf("%+v", r)
	}
	h.setCommit("w1", otaTarget)
	for deadline := time.Now().Add(5 * time.Second); c.Current().State != "succeeded"; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%+v", c.Current())
		}
	}
	for _, n := range c.Current().Nodes {
		if n.State != otaSucceeded || n.TimedOut {
			t.Errorf("node = %+v", n)
		}
	}
}

// The master's own update restarts this server, so its late success is found after a restart.
func TestOTALateMasterIsFoundAfterARestart(t *testing.T) {
	dir := t.TempDir()
	run := OTARun{ID: "ota-1", Target: otaTarget, State: "failed", Nodes: []OTANode{
		{NodeID: "m", Name: "master", Master: true, State: otaFailed, TimedOut: true, StartedAt: time.Now()},
	}}
	b, _ := json.Marshal(run)
	_ = os.WriteFile(filepath.Join(dir, "ota-run.json"), b, 0o644)
	c := newOTACoordinator(newHost(), dir)
	c.poll = time.Millisecond
	c.Resume(context.Background())
	_ = os.WriteFile(filepath.Join(dir, "ota-status.json"), []byte(`{"target":"`+otaTarget+`","state":"done"}`), 0o644)
	for deadline := time.Now().Add(5 * time.Second); c.Current().State != "succeeded"; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%+v", c.Current())
		}
	}
}

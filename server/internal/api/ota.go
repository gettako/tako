package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"gettako.dev/tako/internal/buildinfo"
)

// Node states of an OTA run.
const (
	otaPending    = "pending"
	otaUpdating   = "updating"
	otaSucceeded  = "succeeded"
	otaFailed     = "failed"
	otaRolledBack = "rolled_back"
	otaSkipped    = "skipped"
)

// OTANode is one node's part of an OTA run.
type OTANode struct {
	NodeID    string    `json:"nodeId"`
	Name      string    `json:"name"`
	Master    bool      `json:"master"`
	From      string    `json:"from"`
	State     string    `json:"state"`
	Message   string    `json:"message,omitempty"`
	Log       string    `json:"log,omitempty"` // the node updater's last lines when it failed or rolled back
	StartedAt time.Time `json:"startedAt,omitzero"`
	TimedOut  bool      `json:"timedOut,omitempty"` // failed only because nothing was heard from it
}

// OTARun is a cluster update to one commit. Workers go one at a time, the master last, and the run
// stops at the first node that does not come back on the new build.
type OTARun struct {
	ID         string    `json:"id"`
	Target     string    `json:"target"`
	Tag        string    `json:"tag,omitempty"`     // the release being installed on a stable cluster
	Channel    string    `json:"channel,omitempty"` // set when the run moves the cluster to this channel
	SnapshotID string    `json:"snapshotId,omitempty"`
	State      string    `json:"state"` // running, succeeded or failed
	Message    string    `json:"message,omitempty"`
	StartedAt  time.Time `json:"startedAt"`
	FinishedAt time.Time `json:"finishedAt,omitzero"`
	Nodes      []OTANode `json:"nodes"`
}

// build names what the run installs: the release, or the commit on nightly.
func (r OTARun) build() string { return cmp.Or(r.Tag, short(r.Target)) }

// otaNodeInfo is what the coordinator needs to know about a node right now.
type otaNodeInfo struct {
	ID, Name  string
	Master    bool
	Connected bool
	Commit    string // build the node's agent reports
	Channel   string // channel the node's agent reports
}

// otaHost is the cluster as the coordinator sees it.
type otaHost interface {
	Nodes(ctx context.Context) ([]otaNodeInfo, error)
	// Dispatch sends an agent action and returns the agent's answer.
	Dispatch(ctx context.Context, nodeID, containerID, action string) (string, error)
}

// otaMasterStatus is what the master's updater wrote about its own update; the restarted server
// reads it to learn how the update ended.
type otaMasterStatus struct {
	Target  string `json:"target"`
	State   string `json:"state"`
	Message string `json:"message"`
	Log     string `json:"log"`
	Time    string `json:"time"` // when the updater last wrote, which it keeps doing during a build
}

type otaCoordinator struct {
	host       otaHost
	dir        string // where the run and the master's status live; "" keeps the run in memory only
	poll       time.Duration
	nodeWindow time.Duration // how long a node may go without progress
	nodeLimit  time.Duration // how long a node may take in all, and how long a late result still counts

	mu  sync.Mutex
	run *OTARun
}

func newOTACoordinator(host otaHost, dir string) *otaCoordinator {
	return &otaCoordinator{host: host, dir: dir, poll: 3 * time.Second, nodeWindow: 20 * time.Minute, nodeLimit: 3 * time.Hour}
}

var errOTARunning = errors.New("an update is already running")

// Current returns a copy of the latest run, or nil.
func (c *otaCoordinator) Current() *OTARun {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.run == nil {
		return nil
	}
	cp := *c.run
	cp.Nodes = append([]OTANode(nil), c.run.Nodes...)
	return &cp
}

// Pending lists the nodes that are not on target yet, so a request can tell there is nothing to do.
func (c *otaCoordinator) Pending(ctx context.Context, target, serverCommit string, only []string) ([]otaNodeInfo, error) {
	nodes, err := c.host.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	var out []otaNodeInfo
	for _, n := range selectNodes(nodes, only) {
		commit := n.Commit
		if n.Master && serverCommit != "" {
			commit = serverCommit
		}
		if !sameCommit(commit, target) {
			out = append(out, n)
		}
	}
	return out, nil
}

// selectNodes keeps the nodes named in only, or all of them when only is empty.
func selectNodes(nodes []otaNodeInfo, only []string) []otaNodeInfo {
	if len(only) == 0 {
		return nodes
	}
	want := map[string]bool{}
	for _, id := range only {
		want[id] = true
	}
	var out []otaNodeInfo
	for _, n := range nodes {
		if want[n.ID] {
			out = append(out, n)
		}
	}
	return out
}

// PreflightFailure is a node that cannot take the update, and why.
type PreflightFailure struct {
	NodeID string `json:"nodeId"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Preflight asks every connected selected node whether it can take an update, before anything is
// touched. A node whose agent does not answer the check counts as failing it. Offline nodes are
// skipped later by the run itself, so they are not checked here.
func (c *otaCoordinator) Preflight(ctx context.Context, only []string) ([]PreflightFailure, error) {
	return c.PreflightFor(ctx, "", only)
}

// PreflightFor is Preflight for a node about to take channel (the checks of that channel's
// source: a git remote for nightly, the registry for stable); "" checks the node's own.
func (c *otaCoordinator) PreflightFor(ctx context.Context, channel string, only []string) ([]PreflightFailure, error) {
	nodes, err := c.host.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	nodes = selectNodes(nodes, only)
	results := make([]string, len(nodes))
	var wg sync.WaitGroup
	for i, n := range nodes {
		if !n.Connected {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.host.Dispatch(ctx, n.ID, channel, "ota-preflight"); err != nil {
				results[i] = err.Error()
			}
		}()
	}
	wg.Wait()
	var out []PreflightFailure
	for i, n := range nodes {
		if results[i] != "" {
			out = append(out, PreflightFailure{NodeID: n.ID, Name: n.Name, Reason: results[i]})
		}
	}
	return out, nil
}

// Start begins a run for target over only (every node when empty). When the master is part of it
// it must be connected, since only its agent can update the control plane; workers that are
// offline are skipped and reported.
func (c *otaCoordinator) Start(ctx context.Context, target, snapshotID, serverCommit string, only []string) (*OTARun, error) {
	return c.StartRelease(ctx, "", target, snapshotID, serverCommit, only)
}

// StartRelease is Start for a stable cluster: target is the commit of release tag, which each
// node pulls as an image instead of building the commit.
func (c *otaCoordinator) StartRelease(ctx context.Context, tag, target, snapshotID, serverCommit string, only []string) (*OTARun, error) {
	return c.startRun(ctx, otaStart{Tag: tag, Target: target, SnapshotID: snapshotID, ServerCommit: serverCommit, Only: only})
}

// StartSwitch moves every node to channel, at target (and release tag when the channel is
// stable). It is an update the nodes are told is a switch: they refuse a different channel
// otherwise.
func (c *otaCoordinator) StartSwitch(ctx context.Context, channel, tag, target, snapshotID, serverCommit string) (*OTARun, error) {
	return c.startRun(ctx, otaStart{Channel: channel, Tag: tag, Target: target, SnapshotID: snapshotID, ServerCommit: serverCommit})
}

type otaStart struct {
	Channel, Tag, Target, SnapshotID, ServerCommit string
	Only                                           []string
}

// channelOK says whether a node's reported channel is the wanted one; no wanted channel accepts any.
func channelOK(have, want string) bool {
	return want == "" || normalizeChannel(have) == want
}

func (c *otaCoordinator) startRun(ctx context.Context, o otaStart) (*OTARun, error) {
	target, tag, snapshotID, serverCommit, only, channel := o.Target, o.Tag, o.SnapshotID, o.ServerCommit, o.Only, o.Channel
	nodes, err := c.host.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	nodes = selectNodes(nodes, only)
	if len(nodes) == 0 {
		return nil, errors.New("none of the selected nodes exist")
	}
	c.mu.Lock()
	if c.run != nil && c.run.State == "running" {
		c.mu.Unlock()
		return nil, errOTARunning
	}
	var workers []otaNodeInfo
	var master *otaNodeInfo
	for i := range nodes {
		if nodes[i].Master {
			master = &nodes[i]
		} else {
			workers = append(workers, nodes[i])
		}
	}
	if master != nil && !master.Connected {
		c.mu.Unlock()
		return nil, errors.New("the master node's agent is not connected, so the control plane cannot be updated")
	}
	sort.Slice(workers, func(i, j int) bool { return workers[i].Name < workers[j].Name })

	run := &OTARun{ID: fmt.Sprintf("ota-%d", time.Now().UnixMilli()), Target: target, Tag: tag, Channel: channel, SnapshotID: snapshotID, State: "running", StartedAt: time.Now().UTC()}
	for _, w := range workers {
		n := OTANode{NodeID: w.ID, Name: w.Name, From: w.Commit, State: otaPending}
		switch {
		case sameCommit(w.Commit, target) && channelOK(w.Channel, channel):
			n.State, n.Message = otaSucceeded, "already on this build"
		case !w.Connected:
			n.State, n.Message = otaSkipped, "offline; update it when it is back"
		}
		run.Nodes = append(run.Nodes, n)
	}
	if master != nil {
		m := OTANode{NodeID: master.ID, Name: master.Name, Master: true, From: serverCommit, State: otaPending}
		if sameCommit(serverCommit, target) && sameCommit(master.Commit, target) && channelOK(master.Channel, channel) {
			m.State, m.Message = otaSucceeded, "already on this build"
		}
		run.Nodes = append(run.Nodes, m)
	}
	c.run = run
	c.saveLocked()
	c.mu.Unlock()

	if c.dir != "" {
		_ = os.Remove(filepath.Join(c.dir, "ota-status.json"))
	}
	go c.execute(context.Background())
	return c.Current(), nil
}

// Resume continues a run that was cut short by this server restarting, which is what the master's
// own update does. Any other interruption leaves the nodes as they are and says so.
func (c *otaCoordinator) Resume(ctx context.Context) {
	if c.dir == "" {
		return
	}
	b, err := os.ReadFile(filepath.Join(c.dir, "ota-run.json"))
	if err != nil {
		return
	}
	var run OTARun
	if json.Unmarshal(b, &run) != nil {
		return
	}
	c.mu.Lock()
	c.run = &run
	if run.State == "running" {
		if i := c.updatingLocked(); i < 0 || !run.Nodes[i].Master {
			c.finishLocked(false, "the server restarted in the middle of the update; nodes were left as they were")
		}
	}
	running := c.run.State == "running"
	for i, n := range c.run.Nodes {
		if n.TimedOut { // the master's own update restarts this server
			go c.watchLate(ctx, run.ID, i)
		}
	}
	c.mu.Unlock()
	if running {
		go c.execute(ctx)
	}
}

func (c *otaCoordinator) updatingLocked() int {
	for i, n := range c.run.Nodes {
		if n.State == otaUpdating {
			return i
		}
	}
	return -1
}

// execute walks the run: every node that is still pending, in order, stopping at the first failure.
func (c *otaCoordinator) execute(ctx context.Context) {
	for i := 0; ; i++ {
		c.mu.Lock()
		if i >= len(c.run.Nodes) {
			ok := true
			for _, n := range c.run.Nodes {
				if n.State == otaFailed || n.State == otaRolledBack {
					ok = false
				}
			}
			msg := "every node is on " + c.run.build()
			if c.run.Channel != "" {
				msg = "every node now runs the " + c.run.Channel + " channel at " + c.run.build()
			}
			for _, n := range c.run.Nodes {
				if n.State == otaSkipped {
					msg += "; offline nodes were skipped"
					break
				}
			}
			c.finishLocked(ok, msg)
			c.mu.Unlock()
			return
		}
		n := c.run.Nodes[i]
		c.mu.Unlock()

		switch n.State {
		case otaPending:
			if !c.start(ctx, i) {
				c.haltAfter(i)
				return
			}
		case otaUpdating: // resumed
		default:
			continue
		}
		if !c.await(ctx, i) {
			c.haltAfter(i)
			return
		}
	}
}

// start dispatches the update to node i. An agent too old to know the gated update gets the old
// one; its outcome is still judged by the build it reports afterwards.
func (c *otaCoordinator) start(ctx context.Context, i int) bool {
	c.mu.Lock()
	n, target := c.run.Nodes[i], c.run.Target
	if c.run.Tag != "" {
		target = c.run.Tag + "@" + target // the agent tells the two apart by the @
	}
	if c.run.Channel != "" {
		target = "switch:" + target // only a switch may take a node to another channel
	}
	c.mu.Unlock()

	if _, err := c.host.Dispatch(ctx, n.NodeID, target, "ota-update"); err != nil {
		c.setNode(i, otaFailed, "could not start the update: "+err.Error(), "")
		return false
	}
	c.mu.Lock()
	c.run.Nodes[i].State, c.run.Nodes[i].StartedAt, c.run.Nodes[i].Message = otaUpdating, time.Now().UTC(), "building and restarting"
	c.saveLocked()
	c.mu.Unlock()
	return true
}

// await waits for node i to report the target build. A node that shows no progress for nodeWindow
// counts as failed, and stays watched in case it only was slow.
func (c *otaCoordinator) await(ctx context.Context, i int) bool {
	c.mu.Lock()
	n, run := c.run.Nodes[i], *c.run
	c.mu.Unlock()
	limit := n.StartedAt.Add(c.nodeLimit)
	deadline, seen := n.StartedAt.Add(c.nodeWindow), ""

	for {
		state, st := c.outcome(ctx, n, run)
		if state != "" {
			c.setNode(i, state, st.Message, st.Log)
			return state == otaSucceeded
		}
		// The node's clock may be off, so only a change of its time counts.
		if progress := st.State + st.Time; progress != seen {
			seen, deadline = progress, time.Now().Add(c.nodeWindow)
		}
		if now := time.Now(); now.After(deadline) || now.After(limit) {
			msg := fmt.Sprintf("did not report %s and showed no progress for %s", run.build(), c.nodeWindow.Round(time.Minute))
			if now.After(limit) {
				msg = fmt.Sprintf("did not report %s within %s", run.build(), c.nodeLimit.Round(time.Minute))
			}
			if info := c.info(ctx, n.NodeID); info != nil && info.Connected && info.Commit != "" {
				msg += "; it still runs " + buildinfo.Label(info.Channel, info.Commit)
			}
			if st.State != "" {
				msg += ". Its updater says: " + st.State + ", " + st.Message
			}
			c.mu.Lock()
			c.run.Nodes[i].TimedOut = true
			c.mu.Unlock()
			c.setNode(i, otaFailed, msg, st.Log)
			go c.watchLate(ctx, run.ID, i)
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(c.poll):
		}
	}
}

// outcome returns how the update of node n ended, or "" and what its updater says while it runs. The
// master needs its own updater to say done, which it only does after server, console and agent all
// passed their checks.
func (c *otaCoordinator) outcome(ctx context.Context, n OTANode, run OTARun) (string, otaMasterStatus) {
	var st *otaMasterStatus
	done := false
	if n.Master {
		st = c.masterStatus()
		done = st != nil && sameCommit(st.Target, run.Target) && st.State == "done"
	} else if info := c.info(ctx, n.NodeID); info != nil && info.Connected {
		if done = sameCommit(info.Commit, run.Target) && channelOK(info.Channel, run.Channel); !done {
			st = c.workerStatus(ctx, n.NodeID)
		}
	}
	if done {
		return otaSucceeded, otaMasterStatus{Message: "now on " + run.build()}
	}
	if st == nil || !sameCommit(st.Target, run.Target) {
		return "", otaMasterStatus{}
	}
	switch st.State {
	case "rolled_back":
		return otaRolledBack, *st
	case "failed":
		return otaFailed, *st
	}
	return "", *st
}

// watchLate keeps looking at node i of run id after it timed out. When its update succeeds after all,
// the run goes on with the nodes that were left out because of it.
func (c *otaCoordinator) watchLate(ctx context.Context, id string, i int) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(c.poll):
		}
		c.mu.Lock()
		if c.run.ID != id || time.Since(c.run.Nodes[i].StartedAt) > c.nodeLimit {
			c.mu.Unlock()
			return
		}
		n, run := c.run.Nodes[i], *c.run
		c.mu.Unlock()
		if run.State == "running" { // the run has not taken in the timeout yet
			continue
		}
		state, st := c.outcome(ctx, n, run)
		if state == "" {
			continue
		}
		c.mu.Lock()
		if c.run.ID != id { // a newer run took over meanwhile
			c.mu.Unlock()
			return
		}
		node := &c.run.Nodes[i]
		node.State, node.Message, node.Log, node.TimedOut = state, st.Message, st.Log, false
		if state != otaSucceeded {
			c.run.Message = node.Name + ": " + node.Message
			c.saveLocked()
			c.mu.Unlock()
			return
		}
		for j := range c.run.Nodes {
			if left := &c.run.Nodes[j]; left.State == otaSkipped && left.Message == leftOutBecauseOf(node.Name) {
				left.State, left.Message = otaPending, ""
			}
		}
		c.run.State, c.run.Message, c.run.FinishedAt = "running", "", time.Time{}
		c.saveLocked()
		c.mu.Unlock()
		c.execute(ctx)
		return
	}
}

func leftOutBecauseOf(name string) string { return "not updated because " + name + " did not succeed" }

func (c *otaCoordinator) info(ctx context.Context, id string) *otaNodeInfo {
	nodes, err := c.host.Nodes(ctx)
	if err != nil {
		return nil
	}
	for i := range nodes {
		if nodes[i].ID == id {
			return &nodes[i]
		}
	}
	return nil
}

// workerStatus reads what the updater on a worker left behind, through its agent.
func (c *otaCoordinator) workerStatus(ctx context.Context, nodeID string) *otaMasterStatus {
	out, err := c.host.Dispatch(ctx, nodeID, "", "ota-status")
	if err != nil || out == "" {
		return nil
	}
	var st otaMasterStatus
	if json.Unmarshal([]byte(out), &st) != nil {
		return nil
	}
	return &st
}

func (c *otaCoordinator) masterStatus() *otaMasterStatus {
	if c.dir == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(c.dir, "ota-status.json"))
	if err != nil {
		return nil
	}
	var st otaMasterStatus
	if json.Unmarshal(b, &st) != nil {
		return nil
	}
	return &st
}

func (c *otaCoordinator) setNode(i int, state, msg, log string) {
	c.mu.Lock()
	c.run.Nodes[i].State, c.run.Nodes[i].Message, c.run.Nodes[i].Log = state, msg, log
	c.saveLocked()
	c.mu.Unlock()
}

// haltAfter ends the run after node i did not succeed; nodes behind it are left untouched.
func (c *otaCoordinator) haltAfter(i int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.run.State != "running" {
		return
	}
	for j := i + 1; j < len(c.run.Nodes); j++ {
		if c.run.Nodes[j].State == otaPending {
			c.run.Nodes[j].State, c.run.Nodes[j].Message = otaSkipped, leftOutBecauseOf(c.run.Nodes[i].Name)
		}
	}
	c.finishLocked(false, fmt.Sprintf("%s: %s", c.run.Nodes[i].Name, c.run.Nodes[i].Message))
}

func (c *otaCoordinator) finishLocked(ok bool, msg string) {
	c.run.State, c.run.Message, c.run.FinishedAt = "failed", msg, time.Now().UTC()
	if ok {
		c.run.State = "succeeded"
	}
	c.saveLocked()
}

func (c *otaCoordinator) saveLocked() {
	if c.dir == "" {
		return
	}
	if b, err := json.Marshal(c.run); err == nil {
		_ = os.WriteFile(filepath.Join(c.dir, "ota-run.json"), b, 0o644)
	}
}

func sameCommit(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	return a != "" && b != "" && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a))
}

func short(commit string) string {
	if len(commit) > 7 {
		return commit[:7]
	}
	return commit
}

// normalizeChannel names the channel of a build label: a build from source is nightly, and so is
// one from before builds carried a channel, which called it dev.
func normalizeChannel(channel string) string {
	switch channel {
	case "stable":
		return "stable"
	case "nightly", "dev", "":
		return "nightly"
	}
	return channel
}

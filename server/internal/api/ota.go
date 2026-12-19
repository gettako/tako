package api

import (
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
	StartedAt time.Time `json:"startedAt,omitempty"`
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
	FinishedAt time.Time `json:"finishedAt,omitempty"`
	Nodes      []OTANode `json:"nodes"`
}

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
}

type otaCoordinator struct {
	host       otaHost
	dir        string // where the run and the master's status live; "" keeps the run in memory only
	poll       time.Duration
	nodeWindow time.Duration

	mu  sync.Mutex
	run *OTARun
}

func newOTACoordinator(host otaHost, dir string) *otaCoordinator {
	return &otaCoordinator{host: host, dir: dir, poll: 3 * time.Second, nodeWindow: 20 * time.Minute}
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
			msg := "every node is on " + short(c.run.Target)
			if c.run.Channel != "" {
				msg = "every node now runs the " + c.run.Channel + " channel at " + short(c.run.Target)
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

// await waits for node i to report the target build. The master also needs its own updater to say
// done, which it only does after server, console and agent all passed their checks.
func (c *otaCoordinator) await(ctx context.Context, i int) bool {
	c.mu.Lock()
	n, target, channel := c.run.Nodes[i], c.run.Target, c.run.Channel
	c.mu.Unlock()
	deadline := n.StartedAt.Add(c.nodeWindow)

	for {
		if n.Master {
			if st := c.masterStatus(); st != nil && sameCommit(st.Target, target) {
				switch st.State {
				case "done":
					c.setNode(i, otaSucceeded, "now on "+short(target), "")
					return true
				case "rolled_back":
					c.setNode(i, otaRolledBack, st.Message, st.Log)
					return false
				case "failed":
					c.setNode(i, otaFailed, st.Message, st.Log)
					return false
				}
			}
		} else if info := c.info(ctx, n.NodeID); info != nil && info.Connected {
			if sameCommit(info.Commit, target) && channelOK(info.Channel, channel) {
				c.setNode(i, otaSucceeded, "now on "+short(target), "")
				return true
			}
			// Back on the old build with a verdict from its updater: it rolled back or gave up.
			if st := c.workerStatus(ctx, n.NodeID); st != nil && sameCommit(st.Target, target) {
				switch st.State {
				case "rolled_back":
					c.setNode(i, otaRolledBack, st.Message, st.Log)
					return false
				case "failed":
					c.setNode(i, otaFailed, st.Message, st.Log)
					return false
				}
			}
		}
		if time.Now().After(deadline) {
			msg, log := fmt.Sprintf("did not report %s within %s", short(target), c.nodeWindow.Round(time.Minute)), ""
			if info := c.info(ctx, n.NodeID); info != nil && info.Connected && info.Commit != "" {
				msg += "; it still runs " + short(info.Commit)
			}
			if !n.Master {
				if st := c.workerStatus(ctx, n.NodeID); st != nil && sameCommit(st.Target, target) {
					msg, log = msg+". Its updater says: "+st.State+", "+st.Message, st.Log
				}
			}
			c.setNode(i, otaFailed, msg, log)
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(c.poll):
		}
	}
}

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
			c.run.Nodes[j].State, c.run.Nodes[j].Message = otaSkipped, "not updated because "+c.run.Nodes[i].Name+" did not succeed"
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

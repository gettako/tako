package orchestrator

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gettako.dev/tako/internal/buildinfo"
	"gettako.dev/tako/internal/store/db"
)

// nodeDiagnostics is what the agent answers. See Diagnostics in the agent.
type nodeDiagnostics struct {
	Docker            string          `json:"docker"`
	Storage           string          `json:"storage"`
	DockerError       string          `json:"dockerError"`
	DiskFreeMB        uint64          `json:"diskFreeMb"`
	DiskTotalMB       uint64          `json:"diskTotalMb"`
	MemoryAvailableMB uint64          `json:"memoryAvailableMb"`
	MemoryTotalMB     uint64          `json:"memoryTotalMb"`
	SwapFreeMB        uint64          `json:"swapFreeMb"`
	Containers        []nodeContainer `json:"containers"`
	Others            int             `json:"others"`
	Checks            []struct {
		Address string `json:"address"`
		Error   string `json:"error"`
	} `json:"checks"`
}

type nodeContainer struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Status string `json:"status"`
}

func (o *Orchestrator) askDiagnostics(ctx context.Context, nodeID string) (nodeDiagnostics, error) {
	var d nodeDiagnostics
	err := o.askNode(ctx, nodeID, "diagnostics", 30*time.Second, &d)
	return d, err
}

// askNode has the agent read something about its node, and puts the JSON answer into out.
func (o *Orchestrator) askNode(ctx context.Context, nodeID, action string, timeout time.Duration, out any) error {
	msg, err := o.DispatchContainerActionWithResult(ctx, nodeID, "", action, timeout)
	if err != nil {
		if strings.HasPrefix(err.Error(), "unsupported action") {
			return errors.New("the agent is too old for this, update the node first")
		}
		return err
	}
	if json.Unmarshal([]byte(msg), out) != nil {
		return errors.New("the agent sent an unreadable answer")
	}
	return nil
}

// PortOwner is a program that listens on port 80 or 443 of a node.
type PortOwner struct {
	Port      int    `json:"port"`
	Name      string `json:"name"`
	Container bool   `json:"container"`
}

// IngressPorts names what holds the ports that Traefik needs on a node.
func (o *Orchestrator) IngressPorts(ctx context.Context, nodeID string) ([]PortOwner, error) {
	owners := []PortOwner{}
	err := o.askNode(ctx, nodeID, "ingress-ports", 30*time.Second, &owners)
	return owners, err
}

// DiskUsage is how many bytes Docker keeps on the disk of a node.
type DiskUsage struct {
	Images     int64 `json:"images"`
	Containers int64 `json:"containers"`
	Volumes    int64 `json:"volumes"`
	BuildCache int64 `json:"buildCache"`
	Logs       int64 `json:"logs"`     // of the containers; -1 is unknown
	Prunable   int64 `json:"prunable"` // of the build cache
}

// DiskUsage has a node measure its Docker data, which takes a while with large volumes.
func (o *Orchestrator) DiskUsage(ctx context.Context, nodeID string) (usage DiskUsage, err error) {
	usage.Logs = -1 // what an older agent does not say
	err = o.askNode(ctx, nodeID, "disk-usage", 2*time.Minute, &usage)
	return usage, err
}

// NodeReport describes the state of a node as Markdown, for an issue. It holds nothing that the
// console does not show, and no environment variable, secret or log line. What cannot be read is
// said in the report, as that is when it is needed most.
func (o *Orchestrator) NodeReport(ctx context.Context, n db.Node) string {
	var b strings.Builder
	item := func(name, value string) {
		// One line for each, whatever a name or an error holds.
		fmt.Fprintf(&b, "- %s: %s\n", name, cmp.Or(strings.Join(strings.Fields(value), " "), "unknown"))
	}
	section := func(title string) { fmt.Fprintf(&b, "\n## %s\n\n", title) }

	fmt.Fprintf(&b, "# Tako node report\n\n")
	item("Time", time.Now().UTC().Format(time.RFC3339))
	item("Node", fmt.Sprintf("%s (%s)", n.Name, n.Role))
	item("Tako server", fmt.Sprintf("%s, commit %s", buildinfo.String(), buildinfo.ShortCommit(buildinfo.Commit)))
	agent := ""
	if n.AgentCommit != "" {
		agent = fmt.Sprintf("%s, commit %s (compared to the server: %s)", buildinfo.Label(n.AgentChannel, n.AgentCommit), buildinfo.ShortCommit(n.AgentCommit), buildinfo.Compare(n.AgentCommit, n.AgentBuildTime))
	}
	item("Tako agent", agent)
	connected := "connected"
	if o.GetAgentSession(n.ID) == nil {
		connected = "NOT connected"
	}
	if n.LastHeartbeat.Valid {
		connected += ", last heartbeat " + n.LastHeartbeat.Time.UTC().Format(time.RFC3339)
	}
	item("Agent connection", connected)
	item("System", strings.TrimSpace(n.Os+" "+n.KernelVersion))
	item("Traefik", n.IngressStatus)
	item("Fugu", cmp.Or(o.FuguState(ctx, n.ID), "not installed"))
	if n.Draining != 0 {
		item("Draining", "yes")
	}

	d, err := o.askDiagnostics(ctx, n.ID)
	if err != nil {
		section("Not measured")
		item("The agent did not answer", err.Error())
	} else {
		section("Resources")
		item("Disk", fmt.Sprintf("%d MB free of %d MB", d.DiskFreeMB, d.DiskTotalMB))
		item("Memory", fmt.Sprintf("%d MB available of %d MB, and %d MB of free swap", d.MemoryAvailableMB, d.MemoryTotalMB, d.SwapFreeMB))
		if l, err := o.DeployLimits(ctx, n.ID); err == nil {
			item("A deployment needs", fmt.Sprintf("%d MB of disk and %d MB of memory", l.MinFreeDiskMB, l.MinFreeMemoryMB))
		}

		section("Docker")
		if d.DockerError != "" {
			item("Error", d.DockerError)
		} else {
			item("Version", fmt.Sprintf("%s, %s", d.Docker, d.Storage))
			running := 0
			for _, c := range d.Containers {
				if c.State == "running" {
					running++
				}
			}
			item("Containers of Tako", fmt.Sprintf("%d running, %d not running", running, len(d.Containers)-running))
			item("Other containers", fmt.Sprint(d.Others))
			// The ones that do not run come first.
			slices.SortFunc(d.Containers, func(a, b nodeContainer) int {
				if up := a.State == "running"; up != (b.State == "running") {
					if up {
						return 1
					}
					return -1
				}
				return strings.Compare(a.Name, b.Name)
			})
			section("Containers")
			for _, c := range d.Containers {
				item("`"+c.Name+"`", c.Status)
			}
		}

		section("Connections from the node")
		for _, c := range d.Checks {
			item(c.Address, cmp.Or(c.Error, "ok"))
		}
	}

	rows, err := o.certificateRows(ctx)
	rows = slices.DeleteFunc(rows, func(r certificateRow) bool { return r.nodeID != n.ID })
	if err == nil && len(rows) == 0 {
		return b.String()
	}
	section("Certificates")
	if err != nil {
		item("Error", err.Error())
	}
	for _, r := range rows {
		c := r.certificate(time.Now())
		text := c.Status
		if c.ExpiresAt != "" {
			text += ", expires " + c.ExpiresAt
		}
		item(r.domain, text)
	}
	return b.String()
}

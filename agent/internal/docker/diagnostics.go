package docker

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
)

// DiagnosticsAction asks for the state of the node, for a report that people paste into an issue.
const DiagnosticsAction = "diagnostics"

// Diagnostics is the state of a node. It is read field by field from what Docker and the system say,
// so no environment variable, label, mount, command or log line can get into it.
type Diagnostics struct {
	Docker      string `json:"docker"` // version, or empty with DockerError
	Storage     string `json:"storage"`
	DockerError string `json:"dockerError,omitempty"`

	DiskFreeMB        uint64 `json:"diskFreeMb"`
	DiskTotalMB       uint64 `json:"diskTotalMb"`
	MemoryAvailableMB uint64 `json:"memoryAvailableMb"`
	MemoryTotalMB     uint64 `json:"memoryTotalMb"`
	SwapFreeMB        uint64 `json:"swapFreeMb"`

	Containers []ContainerState `json:"containers"`
	// Others is the number of containers that are not Tako's. Their names are none of its business.
	Others int          `json:"others"`
	Checks []Connection `json:"checks"`
}

type ContainerState struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Status string `json:"status"` // "Exited (1) 5 minutes ago"
}

// Connection says whether the node can open a connection to an address.
type Connection struct {
	Address string `json:"address"`
	Error   string `json:"error,omitempty"`
}

// diagnosticsReach are the places that deployments and updates need.
var diagnosticsReach = []string{"registry-1.docker.io:443", "ghcr.io:443", "github.com:443"}

const diagnosticsDial = 5 * time.Second

// Diagnose only reads. What fails is part of the answer.
func (c *Client) Diagnose(ctx context.Context) Diagnostics {
	d := Diagnostics{Containers: []ContainerState{}, Checks: make([]Connection, len(diagnosticsReach))}
	if u, err := disk.UsageWithContext(ctx, "/"); err == nil { // on the disk of Docker, see checkResources
		d.DiskFreeMB, d.DiskTotalMB = u.Free>>20, u.Total>>20
	}
	if m, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		d.MemoryAvailableMB, d.MemoryTotalMB, d.SwapFreeMB = m.Available>>20, m.Total>>20, m.SwapFree>>20
	}
	if err := c.diagnoseDocker(ctx, &d); err != nil {
		d.DockerError = err.Error()
	}
	var wg sync.WaitGroup
	for i, address := range diagnosticsReach {
		wg.Go(func() {
			d.Checks[i].Address = address
			conn, err := (&net.Dialer{Timeout: diagnosticsDial}).DialContext(ctx, "tcp", address)
			if err != nil {
				d.Checks[i].Error = err.Error()
				return
			}
			_ = conn.Close()
		})
	}
	wg.Wait()
	return d
}

func (c *Client) diagnoseDocker(ctx context.Context, d *Diagnostics) error {
	if c == nil || c.cli == nil {
		return errors.New("docker client not available")
	}
	info, err := c.cli.Info(ctx)
	if err != nil {
		return err
	}
	d.Docker, d.Storage = info.ServerVersion, info.Driver
	list, err := c.cli.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return err
	}
	for _, ctr := range list {
		if name := takoName(ctr); name != "" {
			d.Containers = append(d.Containers, ContainerState{Name: name, State: ctr.State, Status: ctr.Status})
		} else {
			d.Others++
		}
	}
	return nil
}

// takoName is the name of a container that Tako runs, and empty for any other.
func takoName(ctr types.Container) string {
	name := ""
	if len(ctr.Names) > 0 {
		name = strings.TrimPrefix(ctr.Names[0], "/")
	}
	if strings.HasPrefix(name, "tako-") || strings.HasPrefix(ctr.Labels["com.docker.compose.project"], "tako-app-") {
		return name
	}
	return ""
}

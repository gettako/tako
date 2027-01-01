package deploy

import (
	"context"
	"fmt"
	"strconv"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
)

// resourcesStep is the step of a deploy that was refused for the resources of the node. Nothing else
// fails in it, so the master knows by the name to start no rollback.
const resourcesStep = "Queued"

const mib = 1024 * 1024

// freeResources measures the node, in MB. The root of the agent's container is on the disk of
// Docker, where images and builds go. Memory counts swap, and what the system can free at once.
var freeResources = func(ctx context.Context) (diskMB, memoryMB uint64, err error) {
	d, err := disk.UsageWithContext(ctx, "/")
	if err != nil {
		return 0, 0, err
	}
	m, err := mem.VirtualMemoryWithContext(ctx)
	if err != nil {
		return 0, 0, err
	}
	return d.Free / mib, (m.Available + m.SwapFree) / mib, nil
}

// checkResources refuses a deploy that would start with less than the master asks for. The master
// asks for nothing on a rollback, or when an admin turned the check off.
func checkResources(ctx context.Context, env map[string]string, sendLog func(step, msg string, isError bool)) error {
	// The master checked the numbers, and a missing one is 0.
	minDisk, _ := strconv.ParseUint(env["_TAKO_MIN_FREE_DISK_MB"], 10, 64)
	minMemory, _ := strconv.ParseUint(env["_TAKO_MIN_FREE_MEMORY_MB"], 10, 64)
	if minDisk == 0 && minMemory == 0 {
		return nil
	}
	diskMB, memoryMB, err := freeResources(ctx)
	if err != nil {
		sendLog(resourcesStep, fmt.Sprintf("Notice: could not check the free disk and memory of this node: %v", err), false)
		return nil
	}
	refuse := func(what string, free, limit uint64, remedy string) error {
		msg := fmt.Sprintf("Not started: this node has %d MB of %s free, and a deployment needs at least %d MB. %s, or lower the limit under Deploy Limits in the actions of the node.", free, what, limit, remedy)
		sendLog(resourcesStep, msg, true)
		return fmt.Errorf("%s", msg)
	}
	if diskMB < minDisk {
		return refuse("disk", diskMB, minDisk, "Free some space, for example with Prune Docker Cache on the page of the node")
	}
	if memoryMB < minMemory {
		return refuse("memory", memoryMB, minMemory, "Stop something on it or add memory or swap")
	}
	return nil
}

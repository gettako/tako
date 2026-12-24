package deploy

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
)

// hasWritableMount reports whether a container with these binds can write to a volume or host directory.
func hasWritableMount(binds []string) bool {
	return slices.ContainsFunc(binds, func(b string) bool { return !strings.HasSuffix(b, ":ro") })
}

// stopPrevious stops the running containers of a service before the next one starts, and returns
// their IDs. Both have the same data mounted: the new one can wait forever for a file the old one has
// locked, and two database servers on one data directory corrupt it. PostgreSQL does not notice, as
// each one is process 1 of its own container.
func (e *Executor) stopPrevious(ctx context.Context, serviceID, serviceName string, keep []string, sendLog func(step, msg string, isError bool)) ([]string, error) {
	running, err := e.dockerCli.ListContainers(ctx, false)
	if err != nil {
		return nil, fmt.Errorf("listing the containers of the service failed: %w", err)
	}
	// A cancel must not leave the service half stopped.
	ctx = context.WithoutCancel(ctx)
	timeout := int((60 * time.Second).Seconds())
	var stopped []string
	for _, c := range running {
		if !belongsToService(c, serviceID, serviceName) || len(c.Names) == 0 {
			continue
		}
		name := strings.TrimPrefix(c.Names[0], "/")
		if slices.Contains(keep, name) {
			continue
		}
		if err := e.dockerCli.ContainerStop(ctx, c.ID, container.StopOptions{Timeout: &timeout}); err != nil {
			e.restartPrevious(append(stopped, c.ID), sendLog)
			sendLog("Deploy", fmt.Sprintf("Error: the running container %s could not be stopped: %v", name, err), true)
			return nil, fmt.Errorf("the running container %s could not be stopped: %w", name, err)
		}
		stopped = append(stopped, c.ID)
		sendLog("Deploy", fmt.Sprintf("Stopped container %s: the new one uses the same data", name), false)
	}
	return stopped, nil
}

// restartPrevious brings back what stopPrevious stopped after the new container failed.
func (e *Executor) restartPrevious(ids []string, sendLog func(step, msg string, isError bool)) {
	for _, id := range ids {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := e.dockerCli.ContainerStart(ctx, id, container.StartOptions{}); err != nil {
			sendLog("Deploy", fmt.Sprintf("Error: the previous container could not be started again: %v", err), true)
		} else {
			sendLog("Deploy", "Started the previous container again", false)
		}
		cancel()
	}
}

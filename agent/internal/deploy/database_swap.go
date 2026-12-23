package deploy

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"

	"gettako.dev/tako/agent/internal/docker"
)

// stopDatabase stops the running containers of a database service before the next one starts, and
// returns their IDs. Both use the same data volume, and two servers on one data directory corrupt
// it: PostgreSQL does not notice, as each one is process 1 of its own container.
func (e *Executor) stopDatabase(ctx context.Context, serviceID, serviceName string, keep []string, sendLog func(step, msg string, isError bool)) ([]string, error) {
	running, err := e.dockerCli.ListContainers(ctx, false)
	if err != nil {
		return nil, fmt.Errorf("listing the containers of the database failed: %w", err)
	}
	// A cancel must not leave the database half stopped.
	ctx = context.WithoutCancel(ctx)
	timeout := int((60 * time.Second).Seconds())
	var stopped []string
	for _, c := range running {
		if len(c.Names) == 0 {
			continue
		}
		name := strings.TrimPrefix(c.Names[0], "/")
		ours := c.Labels["tako.service.id"] == serviceID
		if c.Labels["tako.service.id"] == "" {
			ours = !docker.OwnedByOther(c, serviceName) && (name == docker.StableHost(serviceName) || strings.HasPrefix(name, docker.StableHost(serviceName)+"-"))
		}
		if !ours || slices.Contains(keep, name) {
			continue
		}
		if err := e.dockerCli.ContainerStop(ctx, c.ID, container.StopOptions{Timeout: &timeout}); err != nil {
			e.restartDatabase(append(stopped, c.ID), sendLog)
			sendLog("Deploy", fmt.Sprintf("Error: the running database container %s could not be stopped: %v", name, err), true)
			return nil, fmt.Errorf("the running database container %s could not be stopped: %w", name, err)
		}
		stopped = append(stopped, c.ID)
		sendLog("Deploy", fmt.Sprintf("Stopped database container %s: the new one uses the same data", name), false)
	}
	return stopped, nil
}

// restartDatabase brings back what stopDatabase stopped after the new container failed.
func (e *Executor) restartDatabase(ids []string, sendLog func(step, msg string, isError bool)) {
	for _, id := range ids {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := e.dockerCli.ContainerStart(ctx, id, container.StartOptions{}); err != nil {
			sendLog("Deploy", fmt.Sprintf("Error: the previous database container could not be started again: %v", err), true)
		} else {
			sendLog("Deploy", "Started the previous database container again", false)
		}
		cancel()
	}
}

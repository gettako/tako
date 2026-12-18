package docker

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// DeploymentContainerStates lists the containers created by deployments (label
// tako.deployment.id), running or not, so the master can resolve a deployment whose executor
// died with the agent. dynamicDir is the Traefik dynamic config directory.
func (c *Client) DeploymentContainerStates(ctx context.Context, dynamicDir string) ([]*takov1.DeploymentContainerState, error) {
	all, err := c.ListContainers(ctx, true)
	if err != nil {
		return nil, err
	}
	var out []*takov1.DeploymentContainerState
	for _, ct := range all {
		depID := ct.Labels["tako.deployment.id"]
		if depID == "" || len(ct.Names) == 0 {
			continue
		}
		name := strings.TrimPrefix(ct.Names[0], "/")
		out = append(out, &takov1.DeploymentContainerState{
			DeploymentId:  depID,
			ContainerName: name,
			State:         ct.State,
			Health:        healthFromStatus(ct.Status),
			Routed:        routeTargets(dynamicDir, ct.Labels["tako.service.name"], name),
		})
	}
	return out, nil
}

// healthFromStatus extracts the health state from Docker's human readable status, for example
// "Up 2 minutes (healthy)" or "Up 3 seconds (health: starting)". It is empty without a health check.
func healthFromStatus(status string) string {
	switch {
	case strings.Contains(status, "(unhealthy)"):
		return "unhealthy"
	case strings.Contains(status, "(healthy)"):
		return "healthy"
	case strings.Contains(status, "(health: starting)"):
		return "starting"
	}
	return ""
}

// routeTargets reports whether the service's canonical route file sends traffic to container.
func routeTargets(dynamicDir, serviceName, container string) bool {
	if dynamicDir == "" || serviceName == "" {
		return false
	}
	b, err := os.ReadFile(filepath.Join(dynamicDir, serviceName+".yml"))
	if err != nil {
		return false
	}
	return strings.Contains(string(b), fmt.Sprintf("http://%s:", container))
}

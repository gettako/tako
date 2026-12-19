package deploy

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
)

// pruneOldDeployments removes older preview containers and orphaned Traefik routes exceeding the retention quota.
func (e *Executor) pruneOldDeployments(
	ctx context.Context,
	req *takov1.DeployRequest,
	dynamicDir string,
	sendLog func(step, msg string, isError bool),
) {
	if e.dockerCli == nil {
		return
	}

	retentionLimit := 2
	if rStr, ok := req.GetEnvVars()["TAKO_PREVIEW_RETENTION"]; ok {
		if rInt, err := strconv.Atoi(rStr); err == nil && rInt > 0 {
			retentionLimit = rInt
		}
	} else if rStr := os.Getenv("TAKO_PREVIEW_RETENTION"); rStr != "" {
		if rInt, err := strconv.Atoi(rStr); err == nil && rInt > 0 {
			retentionLimit = rInt
		}
	}

	serviceID := req.GetServiceId()
	serviceName := req.GetServiceName()

	allContainers, err := e.dockerCli.ListContainers(ctx, true)
	if err != nil {
		return
	}

	var serviceContainers []types.Container
	prefix := fmt.Sprintf("/tako-app-%s-", serviceName)
	exactLegacy := fmt.Sprintf("/tako-app-%s", serviceName)

	for _, c := range allContainers {
		isMatch := false
		if c.Labels["tako.service.id"] == serviceID {
			isMatch = true
		} else {
			for _, n := range c.Names {
				if strings.HasPrefix(n, prefix) || n == exactLegacy {
					isMatch = true
					break
				}
			}
		}
		if isMatch {
			serviceContainers = append(serviceContainers, c)
		}
	}

	// Clean up any orphaned preview YAML files in dynamicDir for which no container exists
	if files, err := filepath.Glob(filepath.Join(dynamicDir, fmt.Sprintf("%s-*.yml", serviceName))); err == nil {
		for _, f := range files {
			base := filepath.Base(f)
			commitPart := strings.TrimSuffix(strings.TrimPrefix(base, serviceName+"-"), ".yml")
			if commitPart != "" && commitPart != serviceName {
				expectedContainer := fmt.Sprintf("tako-app-%s-%s", serviceName, commitPart)
				expectedReplicaPrefix := expectedContainer + "-r"
				containerExists := false
				for _, sc := range allContainers {
					for _, name := range sc.Names {
						clean := strings.TrimPrefix(name, "/")
						if clean == expectedContainer || strings.HasPrefix(clean, expectedReplicaPrefix) {
							containerExists = true
							break
						}
					}
					if containerExists {
						break
					}
				}
				if !containerExists {
					_ = os.Remove(f)
					sendLog("Health check", fmt.Sprintf("Cleaned orphaned Traefik route file %s", base), false)
				}
			}
		}
	}

	// Clean up any zero-byte empty YAML files in dynamicDir
	if allYmls, err := filepath.Glob(filepath.Join(dynamicDir, "*.yml")); err == nil {
		for _, y := range allYmls {
			if fi, err := os.Stat(y); err == nil && fi.Size() == 0 {
				_ = os.Remove(y)
			}
		}
	}

	// Group containers by deployment revision so multi-replica deployments count as a single revision.
	type revisionGroup struct {
		key        string
		maxCreated int64
		containers []types.Container
	}
	groupMap := make(map[string]*revisionGroup)
	for _, c := range serviceContainers {
		revKey := c.Labels["tako.commit.prefix"]
		if revKey == "" {
			for _, n := range c.Names {
				cleanName := strings.TrimPrefix(n, "/")
				if strings.HasPrefix(cleanName, "tako-app-"+serviceName+"-") {
					rest := strings.TrimPrefix(cleanName, "tako-app-"+serviceName+"-")
					if idx := strings.LastIndex(rest, "-r"); idx > 0 {
						if _, err := strconv.Atoi(rest[idx+2:]); err == nil {
							rest = rest[:idx]
						}
					}
					revKey = rest
					break
				}
			}
		}
		if revKey == "" {
			revKey = c.ID
		}
		grp, exists := groupMap[revKey]
		if !exists {
			grp = &revisionGroup{key: revKey, maxCreated: c.Created}
			groupMap[revKey] = grp
		}
		if c.Created > grp.maxCreated {
			grp.maxCreated = c.Created
		}
		grp.containers = append(grp.containers, c)
	}

	if len(groupMap) <= retentionLimit {
		return
	}

	groups := make([]*revisionGroup, 0, len(groupMap))
	for _, grp := range groupMap {
		groups = append(groups, grp)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].maxCreated == groups[j].maxCreated {
			return groups[i].key > groups[j].key
		}
		return groups[i].maxCreated > groups[j].maxCreated
	})

	for i := retentionLimit; i < len(groups); i++ {
		grp := groups[i]
		commitPrefix := grp.key
		stopTimeout := 10
		for _, c := range grp.containers {
			_ = e.dockerCli.ContainerStop(ctx, c.ID, container.StopOptions{Timeout: &stopTimeout})
			_ = e.dockerCli.ContainerRemove(ctx, c.ID, container.RemoveOptions{Force: true})

			shortID := c.ID
			if len(shortID) > 12 {
				shortID = shortID[:12]
			}
			sendLog("Health check", fmt.Sprintf("Pruned older container %s (revision: %s) to maintain retention quota of %d", shortID, commitPrefix, retentionLimit), false)
		}

		if commitPrefix != "" {
			previewConfigPath := filepath.Join(dynamicDir, fmt.Sprintf("%s-%s.yml", serviceName, commitPrefix))
			_ = os.Remove(previewConfigPath)
		}
	}
}

// removeStaleReplicas removes containers of the same revision that the new replica set no longer
// includes, so the running count follows the replica count: a service going from 3 replicas to 2
// leaves no -r2, and one going from 1 to 2 leaves no unsuffixed container behind. keep holds the
// names of the replicas just started.
func (e *Executor) removeStaleReplicas(ctx context.Context, containerName string, keep []string, sendLog func(step, msg string, isError bool)) {
	if e.dockerCli == nil {
		return
	}
	all, err := e.dockerCli.ListContainers(ctx, true)
	if err != nil {
		return
	}
	keepSet := make(map[string]bool, len(keep))
	for _, k := range keep {
		keepSet[k] = true
	}
	stopTimeout := 10
	for _, c := range all {
		for _, n := range c.Names {
			name := strings.TrimPrefix(n, "/")
			if keepSet[name] || !isReplicaOf(name, containerName) {
				continue
			}
			_ = e.dockerCli.ContainerStop(ctx, c.ID, container.StopOptions{Timeout: &stopTimeout})
			_ = e.dockerCli.ContainerRemove(ctx, c.ID, container.RemoveOptions{Force: true})
			sendLog("Deploy", fmt.Sprintf("Removed container %s: the replica count changed", name), false)
			break
		}
	}
}

// isReplicaOf reports whether name is containerName itself or one of its -r<N> replicas.
func isReplicaOf(name, containerName string) bool {
	if name == containerName {
		return true
	}
	idx, ok := strings.CutPrefix(name, containerName+"-r")
	if !ok || idx == "" {
		return false
	}
	_, err := strconv.Atoi(idx)
	return err == nil
}

// removeReplacedRevision removes the containers that served the service before an autoscale
// deploy (prev, read from the canonical route before it was rewritten) once the new replicas
// carry the traffic, together with their per-commit preview routes. Scaling changes only the
// replica count, so keeping the old revision as well would add its containers to the new ones.
func (e *Executor) removeReplacedRevision(ctx context.Context, prev, keep []string, serviceName, commit8, dynamicDir string, sendLog func(step, msg string, isError bool)) {
	if e.dockerCli == nil || len(prev) == 0 {
		return
	}
	all, err := e.dockerCli.ListContainers(ctx, true)
	if err != nil {
		return
	}
	set := func(names []string) map[string]bool {
		m := make(map[string]bool, len(names))
		for _, n := range names {
			m[n] = true
		}
		return m
	}
	prevSet, keepSet := set(prev), set(keep)
	stopTimeout := 10
	for _, c := range all {
		for _, n := range c.Names {
			name := strings.TrimPrefix(n, "/")
			if !prevSet[name] || keepSet[name] {
				continue
			}
			_ = e.dockerCli.ContainerStop(ctx, c.ID, container.StopOptions{Timeout: &stopTimeout})
			_ = e.dockerCli.ContainerRemove(ctx, c.ID, container.RemoveOptions{Force: true})
			if prefix := c.Labels["tako.commit.prefix"]; prefix != "" && prefix != commit8 {
				_ = os.Remove(filepath.Join(dynamicDir, fmt.Sprintf("%s-%s.yml", serviceName, prefix)))
			}
			sendLog("Deploy", fmt.Sprintf("Removed container %s: replaced by the new replicas", name), false)
			break
		}
	}
}

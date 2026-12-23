package deploy

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
)

const (
	// composeStableProbes is how many probes in a row must find every container well.
	composeStableProbes = 10
	// composeSettleProbes is how long a stack may take to get there, unless a health check needs more.
	// An app that restarts a few times until its database answers is normal.
	composeSettleProbes = 60
)

type composeProblem struct {
	container string
	reason    string
	final     bool // waiting longer cannot help
}

// settleCompose waits until every container of the project stays up: running and healthy, or
// finished with exit code 0. On failure it logs the reason and the end of that container's output.
func (e *Executor) settleCompose(ctx context.Context, projectName string, env map[string]string, began time.Time, sendLog func(step, msg string, isError bool)) error {
	if e.dockerCli == nil {
		return ctx.Err()
	}
	sendLog("Health check", "Checking that every container stays up...", false)
	interval := e.probeInterval
	if interval <= 0 {
		interval = time.Second
	}
	budget := composeSettleProbes
	if h, _ := buildContainerHealthConfig("", env, 80); h != nil {
		budget = max(budget, int(healthBudget(h)/time.Second))
	}

	restarts := map[string]int{}
	stable := 0
	for i := 0; ; i++ {
		problem, needs := e.findComposeProblem(ctx, projectName, began, restarts)
		if err := ctx.Err(); err != nil {
			return err
		}
		budget = max(budget, int(needs/time.Second))
		if problem == nil {
			if stable++; stable >= composeStableProbes {
				sendLog("Health check", "Health check passed: every container is up and stable", false)
				return nil
			}
		} else {
			stable = 0
			if problem.final || i >= budget {
				if problem.container != "" {
					e.sendLastOutput(ctx, problem.container, sendLog)
				}
				sendLog("Health check", "Health check FAILED: "+problem.reason, true)
				return fmt.Errorf("compose stack did not stay up: %s", problem.reason)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

// sendLastOutput logs the end of what a failed container printed. Call it before logging the error:
// the master stops reading at the first one.
func (e *Executor) sendLastOutput(ctx context.Context, name string, sendLog func(step, msg string, isError bool)) {
	out, err := e.dockerCli.ContainerLogs(ctx, name, 20)
	if err != nil {
		out = fmt.Sprintf("(could not be read: %v)", err)
	}
	sendLog("Health check", fmt.Sprintf("Last output of %s:\n%s", name, strings.TrimSpace(out)), false)
}

// findComposeProblem looks at the project once. restarts carries the restart counts between calls;
// needs is the longest a health check in the project can take to settle.
func (e *Executor) findComposeProblem(ctx context.Context, projectName string, began time.Time, restarts map[string]int) (problem *composeProblem, needs time.Duration) {
	all, err := e.dockerCli.ListContainers(ctx, true)
	if err != nil {
		return &composeProblem{reason: fmt.Sprintf("could not list the containers: %v", err)}, 0
	}
	for _, c := range all {
		// Containers of `docker compose run` belong to whoever ran them.
		if c.Labels["com.docker.compose.project"] != projectName || strings.EqualFold(c.Labels["com.docker.compose.oneoff"], "true") || len(c.Names) == 0 {
			continue
		}
		name := strings.TrimPrefix(c.Names[0], "/")
		found := composeProblem{container: name}
		info, err := e.dockerCli.ContainerInspect(ctx, name)
		if err != nil {
			found.reason = fmt.Sprintf("container %s could not be inspected: %v", name, err)
		} else {
			needs = max(needs, composeHealthBudget(info))
			before, seen := restarts[name]
			restarts[name] = info.RestartCount
			trouble, final := containerTrouble(info, began, seen && info.RestartCount > before)
			if trouble == "" {
				continue
			}
			found.reason, found.final = fmt.Sprintf("container %s %s", name, trouble), final
		}
		if problem == nil || found.final {
			problem = &found
		}
	}
	return problem, needs
}

// containerTrouble says what is wrong with a container, or "" when it is well. final means it will
// not recover by itself.
func containerTrouble(info types.ContainerJSON, began time.Time, restarted bool) (trouble string, final bool) {
	st := info.State
	exit := fmt.Sprintf("code %d", st.ExitCode)
	if st.OOMKilled {
		exit += ", out of memory"
	}
	if st.Error != "" {
		exit += ": " + st.Error
	}
	switch {
	case st.Restarting:
		return "keeps restarting (last exit " + exit + ")", false
	case !st.Running:
		// Docker gives a container that never ran a finish time in the year 1.
		if at, err := time.Parse(time.RFC3339Nano, st.FinishedAt); err == nil && at.Year() > 1 && at.Before(began) {
			return "", false // stopped before this deploy, which left it alone
		}
		if st.Status != "exited" {
			return "was not started (" + st.Status + ")", false
		}
		if st.ExitCode == 0 {
			return "", false
		}
		return "exited with " + exit, info.HostConfig.RestartPolicy.IsNone()
	case st.Health != nil && st.Health.Status == types.Unhealthy:
		return "is unhealthy", true
	case st.Health != nil && st.Health.Status == types.Starting:
		return "did not pass its health check in time", false
	case restarted:
		return "keeps restarting", false
	}
	return "", false
}

// composeHealthBudget is how long the container's own health check can take, with Docker's defaults
// for what the compose file leaves out.
func composeHealthBudget(info types.ContainerJSON) time.Duration {
	if info.State.Health == nil || info.Config.Healthcheck == nil {
		return 0
	}
	h := container.HealthConfig{Interval: 30 * time.Second, Timeout: 30 * time.Second, Retries: 3, StartPeriod: info.Config.Healthcheck.StartPeriod}
	if v := info.Config.Healthcheck.Interval; v > 0 {
		h.Interval = v
	}
	if v := info.Config.Healthcheck.Timeout; v > 0 {
		h.Timeout = v
	}
	if v := info.Config.Healthcheck.Retries; v > 0 {
		h.Retries = v
	}
	return healthBudget(&h)
}

package deploy

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"gettako.dev/tako/agent/internal/docker"
	"gettako.dev/tako/agent/internal/traefik"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// ComposeCommandRunner executes `docker compose <args...>` inside dir and streams combined output lines.
type ComposeCommandRunner func(ctx context.Context, dir string, args []string, onLine func(string)) error

func defaultComposeProbe(ctx context.Context, bin string, args ...string) error {
	return exec.CommandContext(ctx, bin, args...).Run()
}

// resolveComposeCommand locates an available Docker Compose CLI, preferring the
// `docker compose` v2 plugin and falling back to standalone `docker-compose`.
func resolveComposeCommand(
	ctx context.Context,
	lookPath func(string) (string, error),
	probe func(context.Context, string, ...string) error,
) (string, []string, error) {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	if probe == nil {
		probe = defaultComposeProbe
	}

	if dockerBin, err := lookPath("docker"); err == nil && dockerBin != "" {
		if probeErr := probe(ctx, dockerBin, "compose", "version"); probeErr == nil {
			return dockerBin, []string{"compose"}, nil
		}
	}

	if standaloneBin, err := lookPath("docker-compose"); err == nil && standaloneBin != "" {
		return standaloneBin, nil, nil
	}

	return "", nil, fmt.Errorf("docker compose plugin is not installed (missing docker-cli-compose) and standalone docker-compose binary was not found; install docker-cli-compose or docker-compose on the agent host/image")
}

// commandWaitDelay is how long a cancelled command gets to exit before it is killed. Without it, a
// child that keeps the output open would block the deploy, and every later one of the service.
const commandWaitDelay = 10 * time.Second

func defaultComposeRunner(ctx context.Context, dir string, args []string, onLine func(string)) error {
	bin, prefixArgs, err := resolveComposeCommand(ctx, exec.LookPath, defaultComposeProbe)
	if err != nil {
		return err
	}
	cmdArgs := append(append([]string(nil), prefixArgs...), args...)
	cmd := exec.CommandContext(ctx, bin, cmdArgs...)
	cmd.Dir = dir
	// docker runs Compose as a child process, so a cancel has to reach the whole group.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = commandWaitDelay

	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return err
	}

	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		scanner := bufio.NewScanner(pr)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line != "" && onLine != nil {
				onLine(line)
			}
		}
	}()

	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // whatever ignored SIGTERM; usually nothing is left
	}
	_ = pw.Close()
	<-readDone
	_ = pr.Close()
	return waitErr
}

// composeFinishGrace is how long a deploy cancelled while it replaces containers gets to finish.
const composeFinishGrace = 2 * time.Minute

// outlive returns a context that ends composeFinishGrace after ctx does.
func outlive(ctx context.Context) (context.Context, context.CancelFunc) {
	longer, stop := context.WithCancel(context.WithoutCancel(ctx))
	context.AfterFunc(ctx, func() { time.AfterFunc(composeFinishGrace, stop) })
	return longer, stop
}

// runComposeUp runs up so that a cancel stops it while it pulls or builds, but not once it replaces
// containers: stopping there would leave the service without some of them.
func runComposeUp(ctx context.Context, runner ComposeCommandRunner, dir string, args []string, onLine func(string)) error {
	runCtx, stop := outlive(ctx)
	defer stop()
	unwatch := context.AfterFunc(ctx, stop)
	defer unwatch()
	return runner(runCtx, dir, args, func(line string) {
		if touchesContainers(line) {
			unwatch()
		}
		onLine(line)
	})
}

// touchesContainers reports whether a line of Compose output is about a container, as in
// "Container web-1  Recreate" (v2) or "Recreating web_1 ..." (v1).
func touchesContainers(line string) bool {
	first, rest, _ := strings.Cut(line, " ")
	switch first {
	case "Container", "Creating", "Recreating", "Starting", "Stopping", "Removing":
		return !strings.HasPrefix(rest, "network ") && !strings.HasPrefix(rest, "volume ")
	}
	return false
}

const takoNetwork = "tako-network"

func composeBaseDir() string {
	if custom := strings.TrimSpace(os.Getenv("TAKO_COMPOSE_DIR")); custom != "" {
		return custom
	}
	return filepath.Join(os.TempDir(), "tako-compose")
}

// ComposeProjectName returns the Docker Compose project name Tako uses for a service.
func ComposeProjectName(serviceNameOrContainer string) string {
	return composeProjectName(serviceNameOrContainer)
}

func composeProjectName(serviceNameOrContainer string) string {
	clean := strings.TrimPrefix(strings.TrimSpace(serviceNameOrContainer), "/")
	if strings.HasPrefix(clean, "tako-app-") {
		clean = strings.TrimPrefix(clean, "tako-app-")
	}
	sanitized := traefik.SanitizeName(clean)
	if sanitized == "" {
		sanitized = "app"
	}
	return "tako-app-" + sanitized
}

func formatDotEnvContent(envVars map[string]string) string {
	keys := make([]string, 0, len(envVars))
	for k := range envVars {
		if strings.HasPrefix(k, "_TAKO_") {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	for _, k := range keys {
		v := envVars[k]
		if strings.ContainsAny(v, " \t\n\r\"'$#") {
			escaped := strings.ReplaceAll(v, `\`, `\\`)
			escaped = strings.ReplaceAll(escaped, `"`, `\"`)
			escaped = strings.ReplaceAll(escaped, "\n", `\n`)
			b.WriteString(fmt.Sprintf("%s=\"%s\"\n", k, escaped))
		} else {
			b.WriteString(fmt.Sprintf("%s=%s\n", k, v))
		}
	}
	return b.String()
}

// ErrContainersReplaced means that a cancelled deploy left its new containers in place of the old ones.
var ErrContainersReplaced = errors.New("its new containers were already started")

func (e *Executor) executeComposeDeploy(
	ctx context.Context,
	req *takov1.DeployRequest,
	serviceName string,
	composeContent string,
	sendLog func(step, msg string, isError bool),
) (err error) {
	projectName := composeProjectName(serviceName)
	projectDir := filepath.Join(composeBaseDir(), projectName)
	if err := os.MkdirAll(projectDir, 0o700); err != nil {
		return fmt.Errorf("failed to create compose project directory: %w", err)
	}

	composePath := filepath.Join(projectDir, "compose.yml")
	envPath := filepath.Join(projectDir, ".env")
	deployed, _ := os.ReadFile(composePath) // what runs now, if anything
	deployedEnv, _ := os.ReadFile(envPath)
	up, touched := false, false
	defer func() {
		if err != nil && touched && ctx.Err() != nil {
			err = fmt.Errorf("%w: %w", ErrContainersReplaced, err)
		}
		if err == nil || up {
			return
		}
		// Stop and remove read these files, so they must keep describing the stack that runs.
		if deployed != nil {
			_ = os.WriteFile(composePath, deployed, 0o644)
			_ = os.WriteFile(envPath, deployedEnv, 0o600)
		} else if left, _ := os.ReadFile(composePath); len(composeServiceNames(left)) == 0 {
			_ = os.Remove(composePath)
		}
	}()
	if err := os.WriteFile(composePath, []byte(composeContent), 0o644); err != nil {
		return fmt.Errorf("failed to write compose file: %w", err)
	}

	envContent := formatDotEnvContent(req.GetEnvVars())
	if err := os.WriteFile(envPath, []byte(envContent), 0o600); err != nil {
		return fmt.Errorf("failed to write compose .env file: %w", err)
	}
	_ = os.Chmod(envPath, 0o600)

	runner := e.composeRunner
	if runner == nil {
		runner = defaultComposeRunner
	}

	// With a repository the stack is built from the checked-out source and the repository's own
	// compose file wins over the stored one, which stays on disk for stop/start/remove.
	upFile, upDir, build := composePath, projectDir, false
	if repoURL := normalizeRepoURL(req.GetRepository()); repoURL != "" {
		srcDir := filepath.Join(projectDir, "src")
		if _, err := syncComposeRepo(ctx, repoURL, req.GetBranch(), req.GetCommitHash(), srcDir, sendLog); err != nil {
			return fmt.Errorf("git repository checkout failed: %w", err)
		}
		repoFile, err := findComposeFile(srcDir, req.GetDockerfile())
		switch {
		case err == nil:
			content, readErr := os.ReadFile(repoFile)
			if readErr != nil {
				return fmt.Errorf("failed to read compose file from repository: %w", readErr)
			}
			if strings.TrimSpace(req.GetDockerfile()) == "" {
				if err := checkDetectedCompose(srcDir, repoFile, content, composeContent); err != nil {
					sendLog("Build", err.Error(), true)
					return err
				}
			}
			if err := os.WriteFile(composePath, content, 0o644); err != nil {
				return fmt.Errorf("failed to write compose file: %w", err)
			}
			upFile, upDir = repoFile, filepath.Dir(repoFile)
			sendLog("Build", fmt.Sprintf("Using %s from the repository", strings.TrimPrefix(repoFile, srcDir+string(filepath.Separator))), false)
		case strings.TrimSpace(req.GetDockerfile()) != "":
			sendLog("Build", err.Error(), true)
			return err
		default:
			// No compose file committed: run the stored one against the checkout.
			upFile, upDir = composePath, srcDir
			sendLog("Build", "No compose file in the repository, using the stored compose file", false)
		}
		build = true
	}

	next, _ := os.ReadFile(composePath)
	if gone := missingServices(composeServiceNames(deployed), composeServiceNames(next)); len(gone) > 0 {
		sendLog("Deploy", fmt.Sprintf("Warning: the compose file no longer has %s. Their containers will be removed.", strings.Join(gone, ", ")), false)
		left, err := e.volumesLeftBy(ctx, projectName, gone)
		if err != nil {
			return err
		}
		if len(left) > 0 {
			sendLog("Deploy", fmt.Sprintf("Warning: nothing will use the data in %s any more. The node keeps it.", strings.Join(left, ", ")), false)
		}
	}
	if err := e.checkFreshVolumes(ctx, projectName, next, sendLog); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	sendLog("Deploy", fmt.Sprintf("Deploying Docker Compose stack %s...", projectName), false)
	began := time.Now()
	args := []string{"-p", projectName, "-f", upFile, "--env-file", envPath, "up", "-d", "--remove-orphans"}
	if build {
		args = append(args, "--build")
	}
	if err := runComposeUp(ctx, runner, upDir, args, func(line string) {
		touched = touched || touchesContainers(line)
		sendLog("Deploy", line, false)
	}); err != nil {
		sendLog("Deploy", fmt.Sprintf("Docker Compose deployment failed: %v", err), true)
		return fmt.Errorf("docker compose up failed: %w", err)
	}
	up = true
	// The containers are replaced, so the routes have to follow, even after a cancel.
	finishCtx, stop := outlive(ctx)
	defer stop()
	settle := func() error {
		return e.settleCompose(ctx, projectName, req.GetEnvVars(), began, sendLog)
	}

	dynamicDir := os.Getenv("TAKO_TRAEFIK_DYNAMIC_DIR")
	if dynamicDir == "" {
		dynamicDir = "/etc/tako/traefik/dynamic"
	}
	if msg := req.GetEnvVars()["_TAKO_DOMAIN_ROUTES_ERROR"]; msg != "" {
		sendLog("Routing", msg, true)
		return fmt.Errorf("compose domain routing failed: %s", msg)
	}
	domainAuth, err := parseDomainAuth(req.GetEnvVars())
	if err != nil {
		sendLog("Routing", err.Error(), true)
		return err
	}
	// Per-domain compose targets (one route per target service and port).
	if raw := strings.TrimSpace(req.GetEnvVars()["_TAKO_DOMAIN_ROUTES"]); raw != "" {
		var routes []traefik.ComposeRoute
		if err := json.Unmarshal([]byte(raw), &routes); err != nil {
			sendLog("Routing", fmt.Sprintf("Invalid domain routes: %v", err), true)
			return fmt.Errorf("invalid _TAKO_DOMAIN_ROUTES: %w", err)
		}
		resolve := func(service string) []string {
			if service == "" || e.dockerCli == nil {
				return nil
			}
			all, err := e.dockerCli.ListContainers(finishCtx, false)
			if err != nil {
				return nil
			}
			return docker.ComposeServiceContainers(all, projectName, service)
		}
		// Traefik only sits on tako-network. A service with networks of its own is not on it,
		// so attach every route target before the route is written.
		if err := e.attachRouteTargets(finishCtx, routes, projectName, sendLog); err != nil {
			return err
		}
		maintenance := req.GetEnvVars()["TAKO_MAINTENANCE_MODE"] == "true"
		if err := traefik.WriteComposeRoutes(dynamicDir, serviceName, projectName, routes, maintenance, domainAuth, resolve); err != nil {
			// A target that crashed has no running container to route to: say that instead.
			if settleErr := settle(); settleErr != nil {
				return settleErr
			}
			sendLog("Routing", fmt.Sprintf("Domain routing failed: %v", err), true)
			return fmt.Errorf("compose domain routing failed: %w", err)
		}
	} else if len(req.GetDomains()) > 0 {
		targetPort := 80
		if len(req.GetPorts()) > 0 && req.GetPorts()[0] > 0 {
			targetPort = int(req.GetPorts()[0])
		}
		hasCustomDomain := false
		for _, d := range req.GetDomains() {
			if !traefik.IsWildcardDomain(d) {
				hasCustomDomain = true
				break
			}
		}
		if err := traefik.WriteDynamicConfig(dynamicDir, traefik.RouteConfig{
			ServiceName:     serviceName,
			ConfigName:      serviceName,
			ContainerName:   projectName,
			Domains:         req.GetDomains(),
			TargetPort:      targetPort,
			EnableTLS:       hasCustomDomain,
			Network:         "tako-network",
			MaintenanceMode: req.GetEnvVars()["TAKO_MAINTENANCE_MODE"] == "true",
			Auth:            domainAuth,
		}); err != nil {
			sendLog("Routing", fmt.Sprintf("Domain routing failed: %v", err), true)
			return fmt.Errorf("compose domain routing failed: %w", err)
		}
	}

	if err := settle(); err != nil {
		return err
	}

	sendLog("Live", fmt.Sprintf("Compose stack %s is live and running!", projectName), false)
	return nil
}

// attachRouteTargets connects each container a domain route points at to tako-network, so
// Traefik can reach it even when the compose file defines networks of its own. Containers
// already on the network are left alone.
func (e *Executor) attachRouteTargets(ctx context.Context, routes []traefik.ComposeRoute, projectName string, sendLog func(step, msg string, isError bool)) error {
	if e.dockerCli == nil {
		return nil
	}
	all, err := e.dockerCli.ListContainers(ctx, false)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	for _, route := range routes {
		if route.TargetService == "" || len(route.Domains) == 0 {
			continue
		}
		for _, c := range all {
			if c.Labels["com.docker.compose.project"] != projectName || c.Labels["com.docker.compose.service"] != route.TargetService || len(c.Names) == 0 {
				continue
			}
			name := strings.TrimPrefix(c.Names[0], "/")
			if seen[name] {
				continue
			}
			seen[name] = true
			if c.NetworkSettings != nil {
				if _, ok := c.NetworkSettings.Networks[takoNetwork]; ok {
					continue
				}
			}
			if err := e.dockerCli.NetworkConnect(ctx, takoNetwork, name, nil); err != nil && !strings.Contains(err.Error(), "already exists") {
				sendLog("Routing", fmt.Sprintf("Could not attach %s to %s: %v", name, takoNetwork, err), true)
				return fmt.Errorf("attach %s to %s: %w", name, takoNetwork, err)
			}
			sendLog("Routing", fmt.Sprintf("Attached %s to %s so the ingress can reach it", name, takoNetwork), false)
		}
	}
	return nil
}

// ExecuteComposeAction executes lifecycle actions (stop, start, restart, remove/delete)
// on a Docker Compose-backed service if a persisted compose project exists on disk.
func ExecuteComposeAction(ctx context.Context, serviceOrContainer, action string) (bool, error) {
	return ExecuteComposeActionWithRunner(ctx, serviceOrContainer, action, defaultComposeRunner)
}

// ExecuteComposeActionWithRunner is the testable entry point for compose project lifecycle actions.
func ExecuteComposeActionWithRunner(ctx context.Context, serviceOrContainer, action string, runner ComposeCommandRunner) (bool, error) {
	projectName := composeProjectName(serviceOrContainer)
	projectDir := filepath.Join(composeBaseDir(), projectName)
	composePath := filepath.Join(projectDir, "compose.yml")
	if _, err := os.Stat(composePath); err != nil {
		return false, nil
	}

	if runner == nil {
		runner = defaultComposeRunner
	}

	baseArgs := []string{"-p", projectName, "-f", composePath}
	envPath := filepath.Join(projectDir, ".env")
	if _, err := os.Stat(envPath); err == nil {
		baseArgs = append(baseArgs, "--env-file", envPath)
	}

	switch strings.ToLower(strings.TrimSpace(action)) {
	case "stop":
		return true, runner(ctx, projectDir, append(baseArgs, "stop"), nil)
	case "start":
		return true, runner(ctx, projectDir, append(baseArgs, "start"), nil)
	case "restart":
		return true, runner(ctx, projectDir, append(baseArgs, "restart"), nil)
	case "remove", "delete":
		err := runner(ctx, projectDir, append(baseArgs, "down", "--remove-orphans"), nil)
		_ = os.RemoveAll(projectDir)
		return true, err
	default:
		return false, nil
	}
}

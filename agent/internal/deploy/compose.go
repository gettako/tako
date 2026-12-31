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
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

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

// composeBaseDir is the folder with the files of all stacks. In a container it is next to the state
// file, which is on a mount, so it outlives the container and the host can reach it.
func composeBaseDir() string {
	if custom := strings.TrimSpace(os.Getenv("TAKO_COMPOSE_DIR")); custom != "" {
		return custom
	}
	if state := os.Getenv("TAKO_STATE_FILE"); state != "" {
		if _, err := os.Stat("/.dockerenv"); err == nil {
			return filepath.Join(filepath.Dir(state), "compose")
		}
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
	touchedRunning func(),
) (err error) {
	projectName := composeProjectName(serviceName)
	baseDir, ownImage, err := e.hostComposeDir(ctx, composeBaseDir())
	if err != nil {
		return err
	}
	projectDir := filepath.Join(baseDir, projectName)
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
	upFile, upDir, build, storedForRepo := composePath, projectDir, false, false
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
			upFile, upDir, storedForRepo = composePath, srcDir, true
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
	project := []string{"-p", projectName, "-f", upFile}
	if limits := composeLogLimits(next); limits != nil {
		limitsPath := filepath.Join(projectDir, logLimitsFile)
		if err := os.WriteFile(limitsPath, limits, 0o644); err != nil {
			return fmt.Errorf("failed to write the log limits of the stack: %w", err)
		}
		project = append(project, "-f", limitsPath)
	}
	project = append(project, "--env-file", envPath)
	if storedForRepo {
		// Compose starts relative paths at the folder of the file, not at the one it runs in.
		project = append(project, "--project-directory", upDir)
	}
	built := false
	buildImages := func() error {
		if !build || built {
			return nil
		}
		if err := runner(ctx, upDir, append(slices.Clone(project), "build"), func(line string) { sendLog("Build", line, false) }); err != nil {
			sendLog("Build", fmt.Sprintf("Docker Compose build failed: %v", err), true)
			return fmt.Errorf("docker compose build failed: %w", err)
		}
		built = true
		return nil
	}
	missing := missingEnvFiles(next, upDir)
	for _, name := range missing {
		if name != ".env" {
			msg := fmt.Sprintf("The compose file needs the env file %s, which is not in the repository. Commit it, or use \"env_file: .env\", which gets the variables of this service.", name)
			sendLog("Deploy", msg, true)
			return fmt.Errorf("%s", msg)
		}
	}
	move, err := e.moveFromTmp(ctx, ownImage, projectName, projectDir, buildImages, sendLog)
	defer func() {
		if !up && !touched {
			undoCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), composeFinishGrace)
			defer stop()
			move.undo(undoCtx, sendLog)
		} else if doneErr := move.done(); doneErr != nil && err == nil {
			err = fmt.Errorf("recording where the data of the stack is failed: %w", doneErr)
		}
	}()
	if err == nil && storedForRepo {
		err = move.moveIntoCheckout(ctx, projectName, buildImages, sendLog)
	}
	if len(move.stopped) > 0 {
		touchedRunning()
	}
	if err != nil {
		sendLog("Deploy", err.Error(), true)
		return err
	}
	if len(missing) > 0 {
		// The file is there only while the containers are created: it holds secrets, and a build
		// could copy it into an image.
		if err := buildImages(); err != nil {
			return err
		}
		given := filepath.Join(upDir, ".env")
		if err := os.WriteFile(given, []byte(envContent), 0o600); err != nil {
			return fmt.Errorf("failed to write the env file of the stack: %w", err)
		}
		defer os.Remove(given)
	}
	sendLog("Deploy", fmt.Sprintf("Deploying Docker Compose stack %s...", projectName), false)
	began := time.Now()
	args := append(slices.Clone(project), "up", "-d", "--remove-orphans")
	if build && !built {
		args = append(args, "--build")
	}
	if err := runComposeUp(ctx, runner, upDir, args, func(line string) {
		if touchesContainers(line) {
			touched = true
			touchedRunning()
		}
		sendLog("Deploy", line, false)
	}); err != nil {
		sendLog("Deploy", fmt.Sprintf("Docker Compose deployment failed: %v", err), true)
		return fmt.Errorf("docker compose up failed: %w", err)
	}
	up = true
	touchedRunning()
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
	rateLimit, err := parseRateLimit(req.GetEnvVars())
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
		maintenance := req.GetEnvVars()["TAKO_MAINTENANCE_MODE"] == "true"
		if err := e.RouteCompose(finishCtx, dynamicDir, serviceName, routes, maintenance, domainAuth, rateLimit, nil, sendLog); err != nil {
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
			RateLimit:       rateLimit,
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
		return true, errors.Join(err, removeComposeProject(projectDir))
	default:
		return false, nil
	}
}

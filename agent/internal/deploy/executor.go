package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gettako.dev/tako/agent/internal/docker"
	"gettako.dev/tako/agent/internal/traefik"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/go-connections/nat"
)

// Executor coordinates container deployment lifecycle on worker nodes:
// image pulling/building, container configuration, Traefik edge routing,
// health probe verification, and preview deployment pruning.
type Executor struct {
	dockerCli            dockerEngine
	composeRunner        ComposeCommandRunner
	probeInterval        time.Duration
	traefikConvergeDelay time.Duration

	locksMu sync.Mutex
	locks   map[string]chan struct{} // by compose project name, see LockService
}

// LockService waits for the running deploy of a service to finish, its cleanup included, and keeps
// others out until unlock is called. It gives up when ctx ends.
func (e *Executor) LockService(ctx context.Context, service string) (unlock func(), err error) {
	key := composeProjectName(service)
	e.locksMu.Lock()
	if e.locks == nil {
		e.locks = make(map[string]chan struct{})
	}
	lock := e.locks[key]
	if lock == nil {
		lock = make(chan struct{}, 1)
		e.locks[key] = lock
	}
	e.locksMu.Unlock()

	select {
	case lock <- struct{}{}:
		return func() { <-lock }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// untouchedError is the error of a deploy that did not touch the running version of the service.
type untouchedError struct{ error }

func (e untouchedError) Unwrap() error { return e.error }

// PreviousUntouched reports whether a deploy failed without touching the running version of the service.
func PreviousUntouched(err error) bool {
	var untouched untouchedError
	return errors.As(err, &untouched)
}

// terminalCodes are the colors and other control sequences that build tools print for a terminal.
var terminalCodes = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)

// NewExecutor creates a new deploy Executor backed by the local Docker engine.
func NewExecutor(dockerCli *docker.Client) *Executor {
	var eng dockerEngine
	if dockerCli != nil {
		eng = &dockerClientAdapter{cli: dockerCli}
	}
	return &Executor{
		dockerCli:            eng,
		probeInterval:        1 * time.Second,
		traefikConvergeDelay: 1 * time.Second,
	}
}

// ExecuteDeploy executes a deployment using a gRPC stream for log delivery.
func (e *Executor) ExecuteDeploy(
	ctx context.Context,
	req *takov1.DeployRequest,
	stream takov1.DeploymentService_DeployServer,
) error {
	var onLogChunk func(chunk *takov1.DeployLogChunk)
	if stream != nil {
		onLogChunk = func(chunk *takov1.DeployLogChunk) {
			_ = stream.Send(chunk)
		}
	}
	return e.ExecuteDeployWithCallback(ctx, req, onLogChunk)
}

// ExecuteDeployWithCallback manages the container deployment lifecycle: pulling or building
// the application image, configuring Traefik preview routes, launching isolated Docker containers,
// verifying health check probes, promoting canonical routing, and pruning older preview deployments.
func (e *Executor) ExecuteDeployWithCallback(
	ctx context.Context,
	req *takov1.DeployRequest,
	onLogChunk func(chunk *takov1.DeployLogChunk),
) (err error) {
	depID := req.GetDeploymentId()
	serviceName := req.GetServiceName()
	if serviceName == "" {
		serviceName = req.GetServiceId()
	}

	var touched atomic.Bool // the running version of the service, or its route, was stopped or changed
	defer func() {
		if err != nil && !touched.Load() {
			err = untouchedError{err}
		}
	}()

	sendLog := func(step, msg string, isError bool) {
		plain := terminalCodes.ReplaceAllString(msg, "")
		if plain != msg && strings.TrimSpace(plain) == "" {
			return // Docker sends some colors as a line of their own
		}
		msg = plain
		// The master takes the first error for the end of the deploy, but a cancelled one still has to
		// clean up. The caller reports it when that is done.
		isError = isError && ctx.Err() == nil
		chunk := &takov1.DeployLogChunk{
			DeploymentId: depID,
			Step:         step,
			Message:      msg,
			Timestamp:    time.Now().Unix(),
			IsError:      isError,

			PreviousUntouched: isError && !touched.Load(),
		}
		if onLogChunk != nil {
			onLogChunk(chunk)
		}
		log.Printf("[deploy-%s] [%s] %s", depID, step, msg)
	}

	sendLog("Queued", fmt.Sprintf("Deployment %s initialized for service %s", depID, serviceName), false)

	unlock, err := e.LockService(ctx, serviceName)
	if err != nil {
		return err
	}
	defer unlock()
	if err := ctx.Err(); err != nil {
		return err
	}

	if err := checkResources(ctx, req.GetEnvVars(), sendLog); err != nil {
		return err
	}

	ctx, forgetKey, err := withDeployKey(ctx, req.GetEnvVars()["_TAKO_DEPLOY_KEY"])
	if err != nil {
		return fmt.Errorf("writing the deploy key of the service: %w", err)
	}
	defer forgetKey()

	// If a Docker Compose definition was supplied, delegate to the compose runner.
	if rawCompose := req.GetEnvVars()["_TAKO_COMPOSE_FILE"]; strings.TrimSpace(rawCompose) != "" {
		return e.executeComposeDeploy(ctx, req, serviceName, rawCompose, sendLog, func() { touched.Store(true) })
	}
	if req.GetEnvVars()["_TAKO_COMPOSE_FROM_GIT"] == "1" {
		return e.executeComposeDeploy(ctx, req, serviceName, "", sendLog, func() { touched.Store(true) })
	}

	commit8 := req.GetCommitHash()
	if len(commit8) > 8 {
		commit8 = commit8[:8]
	}
	if commit8 == "" || commit8 == "main" || commit8 == "master" {
		cleanDep := strings.TrimPrefix(depID, "dep-")
		if len(cleanDep) >= 8 {
			commit8 = cleanDep[:8]
		} else {
			commit8 = "preview"
		}
	}

	// containerName is tako-app-<slug>-<commit8> to isolate deployments
	containerName := fmt.Sprintf("tako-app-%s-%s", serviceName, commit8)

	// Step 1: Pull or Build Image
	targetImage := req.GetImage()
	if targetImage == "" {
		targetImage = fmt.Sprintf("tako/%s:%s", serviceName, commit8)
	}

	if req.GetRepository() != "" {
		actualHash, err := e.handleGitBuild(ctx, req, targetImage, sendLog)
		if err != nil {
			return fmt.Errorf("git repository build failed: %w", err)
		}
		if actualHash != "" && (req.GetCommitHash() == "" || req.GetCommitHash() == "main" || req.GetCommitHash() == "master") {
			commit8 = actualHash
			if len(commit8) > 8 {
				commit8 = commit8[:8]
			}
			containerName = fmt.Sprintf("tako-app-%s-%s", serviceName, commit8)
		}
		sendLog("Push/Load image", fmt.Sprintf("Image %s ready for deployment", targetImage), false)
	} else if e.dockerCli != nil && req.GetImage() != "" {
		sendLog("Push/Load image", fmt.Sprintf("Pulling image %s...", targetImage), false)
		pullOpts := image.PullOptions{}
		if auth := req.GetEnvVars()["_TAKO_REGISTRY_AUTH"]; auth != "" {
			pullOpts.RegistryAuth = auth
			sendLog("Push/Load image", "Authenticating with private image registry...", false)
		}
		reader, err := e.dockerCli.ImagePull(ctx, targetImage, pullOpts)
		if err == nil {
			// The daemon reports a failed pull inside the stream as often as in the call.
			_, err = io.Copy(io.Discard, reader)
			_ = reader.Close()
		}
		if err == nil {
			sendLog("Push/Load image", fmt.Sprintf("Successfully pulled %s", targetImage), false)
		} else {
			// A local copy is only an honest fallback offline and without registry credentials:
			// with credentials set, a failed pull must not quietly run a stale image.
			_, _, inspectErr := e.dockerCli.ImageInspectWithRaw(ctx, targetImage)
			if pullOpts.RegistryAuth != "" || inspectErr != nil {
				sendLog("Push/Load image", fmt.Sprintf("Error: pull failed: %v", err), true)
				return fmt.Errorf("pull failed: %w", err)
			}
			sendLog("Push/Load image", fmt.Sprintf("Notice: pull failed (%v), using the image already on this node", err), false)
		}
	} else {
		sendLog("Push/Load image", fmt.Sprintf("Using specified image %s", targetImage), false)
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	// Step 2: Prepare Traefik Labels & Dynamic Config
	targetPort := 80
	if len(req.GetPorts()) > 0 && req.GetPorts()[0] > 0 {
		targetPort = int(req.GetPorts()[0])
	}

	// Determine whether any production (non-preview) custom domain is present
	hasCustomDomain := false
	for _, d := range req.GetDomains() {
		if !traefik.IsWildcardDomain(d) {
			hasCustomDomain = true
			break
		}
	}

	// Domains restricted to a path prefix arrive separately so they never act as host catch-alls.
	var pathRoutes []traefik.PathRoute
	if raw := strings.TrimSpace(req.GetEnvVars()["_TAKO_PATH_ROUTES"]); raw != "" {
		if err := json.Unmarshal([]byte(raw), &pathRoutes); err != nil {
			return fmt.Errorf("invalid _TAKO_PATH_ROUTES: %w", err)
		}
		for _, pr := range pathRoutes {
			if pr.EnableTLS {
				hasCustomDomain = true
			}
		}
	}

	var hostRoutes map[string]traefik.HostRoute
	if raw := req.GetEnvVars()["_TAKO_HOST_ROUTES"]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &hostRoutes); err != nil {
			return fmt.Errorf("invalid _TAKO_HOST_ROUTES: %w", err)
		}
	}

	domainAuth, err := parseDomainAuth(req.GetEnvVars())
	if err != nil {
		return err
	}

	rateLimit, err := parseRateLimit(req.GetEnvVars())
	if err != nil {
		return err
	}

	// Separate preview domain (sslip.io / nip.io / xip.io) from canonical/custom domains
	var previewDomains []string
	var canonicalDomains []string

	for _, d := range req.GetDomains() {
		trimmed := strings.TrimSpace(d)
		if trimmed == "" {
			continue
		}
		if traefik.IsWildcardDomain(trimmed) {
			if strings.HasPrefix(trimmed, commit8+"-") {
				previewDomains = append(previewDomains, trimmed)
			}
			canonicalDomains = append(canonicalDomains, trimmed)
		} else {
			canonicalDomains = append(canonicalDomains, trimmed)
		}
	}

	// If no commit-specific preview domain was found, fallback to wildcard preview domains only
	if len(previewDomains) == 0 {
		for _, d := range req.GetDomains() {
			if trimmed := strings.TrimSpace(d); traefik.IsWildcardDomain(trimmed) {
				previewDomains = append(previewDomains, trimmed)
			}
		}
	}

	dynamicDir := os.Getenv("TAKO_TRAEFIK_DYNAMIC_DIR")
	if dynamicDir == "" {
		dynamicDir = "/etc/tako/traefik/dynamic"
	}

	// Read before this deploy rewrites the canonical route: these are the replicas an autoscale
	// deploy replaces.
	var replacedHosts []string
	if req.GetEnvVars()["_TAKO_REPLACE_LIVE"] == "true" {
		replacedHosts = traefik.ServerHosts(dynamicDir, serviceName)
	}

	replicas := parseDesiredReplicas(req.GetEnvVars())
	replicaNames := make([]string, 0, replicas)
	if replicas == 1 {
		replicaNames = append(replicaNames, containerName)
	} else {
		for idx := 0; idx < replicas; idx++ {
			replicaNames = append(replicaNames, fmt.Sprintf("%s-r%d", containerName, idx))
		}
	}

	maintenance := req.GetEnvVars()["TAKO_MAINTENANCE_MODE"] == "true"

	// Redeploying a revision replaces its containers under the same names, and the route may already
	// point at them.
	replaced := map[string]bool{}
	if e.dockerCli != nil {
		running, err := e.dockerCli.ListContainers(ctx, false)
		if err != nil {
			sendLog("Deploy", fmt.Sprintf("Error: could not list the running containers: %v", err), true)
			return fmt.Errorf("list running containers: %w", err)
		}
		for _, c := range running {
			for _, n := range c.Names {
				replaced[strings.TrimPrefix(n, "/")] = true
			}
		}
	}

	// 1. Write preview dynamic config specifically for this commit (if preview domains present)
	if len(previewDomains) > 0 {
		previewCfg := traefik.RouteConfig{
			ServiceName:    serviceName,
			ConfigName:     fmt.Sprintf("%s-%s", serviceName, commit8),
			ContainerName:  replicaNames[0],
			ContainerNames: replicaNames,
			Domains:        previewDomains,
			TargetPort:     targetPort,
			EnableTLS:      false,
			Network:        "tako-network",
			Priority:       traefik.PreviewPriority,
			Auth:           domainAuth,
			RateLimit:      rateLimit,

			MaintenanceMode: maintenance,
		}
		if err := traefik.WriteDynamicConfig(dynamicDir, previewCfg); err != nil {
			sendLog("Deploy", fmt.Sprintf("Error: could not write the preview route: %v", err), true)
			return fmt.Errorf("failed to write preview route: %w", err)
		}
	}
	if err := traefik.SyncPreviews(dynamicDir, serviceName, domainAuth, maintenance, rateLimit); err != nil {
		return fmt.Errorf("updating preview routes failed: %w", err)
	}

	labels := map[string]string{
		"tako.service.id":    req.GetServiceId(),
		"tako.service.name":  serviceName,
		"tako.deployment.id": depID,
		"tako.commit.prefix": commit8,
	}

	if len(req.GetDomains()) > 0 {
		sendLog("Deploy", fmt.Sprintf("Prepared Traefik routing rules for %d domains (port %d, replicas %d)", len(req.GetDomains()), targetPort, replicas), false)
	} else if req.GetPublishToHost() {
		sendLog("Deploy", fmt.Sprintf("Direct TCP host port exposure (port %d, no HTTP routing)", targetPort), false)
	}

	// Step 3: Run Container(s)
	var healthConfig *container.HealthConfig
	if e.dockerCli != nil {
		// Convert env vars map to slice (skip internal Tako orchestrator signals)
		envList := make([]string, 0, len(req.GetEnvVars()))
		for k, v := range req.GetEnvVars() {
			if strings.HasPrefix(k, "_TAKO_") {
				continue
			}
			envList = append(envList, fmt.Sprintf("%s=%s", k, v))
		}

		endpoint := &network.EndpointSettings{}
		var pgData string
		var anonymousVolumes map[string]string
		if isDatabaseWorkload(targetImage, req.GetEnvVars()) {
			endpoint.Aliases = []string{docker.StableHost(serviceName)}
			var err error
			engine := databaseEngine(targetImage, req.GetEnvVars())
			if engine == enginePostgres {
				if pgData, err = e.postgresDataDir(ctx, targetImage, req.GetEnvVars()); err != nil {
					sendLog("Deploy", fmt.Sprintf("Notice: %v. Using the volume path of PostgreSQL 17 and earlier", err), false)
				}
			}
			if anonymousVolumes, err = e.anonymousDataVolumes(ctx, req.GetServiceId(), serviceName, databaseDataTarget(engine, pgData)); err != nil {
				sendLog("Deploy", fmt.Sprintf("Error: %v", err), true)
				return err
			}
		}
		binds := buildContainerBinds(serviceName, targetImage, req.GetEnvVars(), pgData, anonymousVolumes)
		var stoppedPrevious []string
		if isDatabaseWorkload(targetImage, req.GetEnvVars()) || hasWritableMount(binds) {
			var err error
			touched.Store(true)
			if stoppedPrevious, err = e.stopPrevious(ctx, req.GetServiceId(), serviceName, replicaNames, sendLog); err != nil {
				return err
			}
		}
		networkingConfig := &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{"tako-network": endpoint}}

		exposedPorts, portBindings, hostPortsToRelease, portLogs := buildContainerPorts(targetImage, req.GetEnvVars(), targetPort, req.GetPublishToHost())
		var releasedPorts []releasedContainer
		for _, hp := range hostPortsToRelease {
			if ctx.Err() != nil {
				break
			}
			releasedPorts = append(releasedPorts, e.releaseServiceHostPort(ctx, req.GetServiceId(), serviceName, replicaNames[0], hp, sendLog)...)
		}
		if len(releasedPorts) > 0 {
			touched.Store(true)
		}
		for _, pl := range portLogs {
			sendLog("Deploy", pl, false)
		}

		var containerResources container.Resources
		if req.GetCpuLimit() > 0 {
			containerResources.NanoCPUs = int64(req.GetCpuLimit() * 1e9)
		}
		if req.GetMemoryLimitMb() > 0 {
			memBytes := req.GetMemoryLimitMb() * 1024 * 1024
			containerResources.Memory = memBytes
			containerResources.MemorySwap = memBytes
		}

		var healthDesc string
		healthConfig, healthDesc = buildContainerHealthConfig(targetImage, req.GetEnvVars(), targetPort)
		var probeBudget time.Duration
		if healthConfig != nil && healthDesc != "" {
			probeBudget = healthBudget(healthConfig)
			sendLog("Health check", healthDesc, false)
		}

		// Set once the image turns out not to have what the check inside the container needs.
		var appProbe, agentProbe *httpProbe
		if healthConfig != nil {
			appProbe = httpProbeOf(targetImage, req.GetEnvVars(), targetPort, healthConfig.Timeout)
		}

		containerCmd := buildDatabaseContainerCmd(targetImage, req.GetEnvVars())

		cleanupReplicas := func(started []string) {
			previewRoute := filepath.Join(dynamicDir, fmt.Sprintf("%s-%s.yml", serviceName, commit8))
			all := len(started)
			if ctx.Err() != nil {
				// A cancelled deploy must not take down what served before it: the replacement stays.
				if replaced[replicaNames[0]] {
					previewRoute = ""
				}
				started = slices.DeleteFunc(slices.Clone(started), func(name string) bool { return replaced[name] })
			}
			if previewRoute != "" {
				_ = os.Remove(previewRoute)
			}
			for _, name := range started {
				cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				_ = e.dockerCli.ContainerStop(cleanupCtx, name, container.StopOptions{})
				if err := e.dockerCli.ContainerRemove(cleanupCtx, name, container.RemoveOptions{Force: true}); err != nil {
					sendLog("Deploy", fmt.Sprintf("Notice: container %s could not be removed: %v", name, err), false)
				}
				cancel()
			}
			if len(started) == all { // a replacement that stays has the host ports
				e.returnHostPorts(releasedPorts, sendLog)
			}
			e.restartPrevious(stoppedPrevious, sendLog)
		}

		var startedReplicas []string
		for idx, rName := range replicaNames {
			if err := ctx.Err(); err != nil {
				cleanupReplicas(startedReplicas)
				return err
			}
			// A cancel between removing the old container and starting its replacement would leave none.
			ctx := context.WithoutCancel(ctx)
			if replaced[rName] {
				touched.Store(true)
			}
			// Stop & remove existing container with the same name if exists (re-deploying same commit)
			_ = e.dockerCli.ContainerStop(ctx, rName, container.StopOptions{})
			_ = e.dockerCli.ContainerRemove(ctx, rName, container.RemoveOptions{Force: true})

			replicaLabels := make(map[string]string, len(labels)+1)
			for lk, lv := range labels {
				replicaLabels[lk] = lv
			}
			if replicas > 1 {
				replicaLabels["tako.replica.index"] = strconv.Itoa(idx)
			}

			// Bind static host ports ONLY on replica 0 so replicas 1..N never collide on host ports.
			var replicaPortBindings nat.PortMap
			if idx == 0 {
				replicaPortBindings = portBindings
			}

			create := func(ports nat.PortMap) (container.CreateResponse, error) {
				return e.dockerCli.ContainerCreate(
					ctx,
					&container.Config{
						Image:        targetImage,
						Cmd:          containerCmd,
						Env:          envList,
						Labels:       replicaLabels,
						ExposedPorts: exposedPorts,
						Healthcheck:  healthConfig,
					},
					&container.HostConfig{
						RestartPolicy: container.RestartPolicy{Name: "unless-stopped"},
						PortBindings:  ports,
						Resources:     containerResources,
						Binds:         binds,
						LogConfig:     logLimits,
					},
					networkingConfig,
					nil,
					rName,
				)
			}
			resp, err := create(replicaPortBindings)
			if err == nil && idx == 0 && appProbe != nil && e.lacksHTTPProbeTools(ctx, resp.ID, targetImage, req.GetEnvVars()) {
				sendLog("Health check", "The image has no shell with wget or curl, so the agent makes this check over the network. It runs only during the deployment", false)
				agentProbe, healthConfig = appProbe, nil
				_ = e.dockerCli.ContainerRemove(ctx, resp.ID, container.RemoveOptions{Force: true})
				resp, err = create(replicaPortBindings)
			}
			if err == nil {
				startErr := e.dockerCli.ContainerStart(ctx, resp.ID, container.StartOptions{})
				// A busy host port must only cost us that one binding: retry without it and keep the rest.
				for remaining := replicaPortBindings; startErr != nil && isPortConflict(startErr) && len(remaining) > 0; {
					var dropped []string
					remaining, dropped = dropConflictingBinding(remaining, startErr.Error())
					sendLog("Deploy", fmt.Sprintf("Notice: host port conflict (%v). Dropping binding(s) %s and keeping %d other port(s).", startErr, strings.Join(dropped, ", "), countBindings(remaining)), false)

					_ = e.dockerCli.ContainerRemove(ctx, resp.ID, container.RemoveOptions{Force: true})
					respRetry, createRetryErr := create(remaining)
					if createRetryErr != nil {
						startErr = createRetryErr
						break
					}
					resp = respRetry
					startErr = e.dockerCli.ContainerStart(ctx, resp.ID, container.StartOptions{})
				}

				if startErr != nil {
					cleanupReplicas(startedReplicas)
					shortID := resp.ID
					if len(shortID) > 12 {
						shortID = shortID[:12]
					}
					sendLog("Deploy", fmt.Sprintf("Error: could not start container %s (%s): %v", shortID, rName, startErr), true)
					return fmt.Errorf("failed to start container %s: %w", shortID, startErr)
				}
				shortID := resp.ID
				if len(shortID) > 12 {
					shortID = shortID[:12]
				}
				startedReplicas = append(startedReplicas, rName)
				sendLog("Deploy", fmt.Sprintf("Container %s (%s) started successfully", shortID, rName), false)
			} else {
				cleanupReplicas(startedReplicas)
				sendLog("Deploy", fmt.Sprintf("Error: could not create container %s: %v", rName, err), true)
				return fmt.Errorf("failed to create container %s: %w", rName, err)
			}
		}

		// Step 4: Health Check & Live (verify ALL replicas)
		sendLog("Health check", "Verifying service container status...", false)
		maxAttempts := composeSettleProbes
		if healthConfig != nil {
			maxAttempts = max(35, int(healthBudget(healthConfig)/time.Second))
		} else if agentProbe != nil {
			maxAttempts = max(35, int(probeBudget/time.Second))
		}

		for _, rName := range replicaNames {
			healthy := false
			var lastInspectErr, lastProbeErr error
			restarts, stable := 0, 0

			for i := 0; i < maxAttempts; i++ {
				if i > 0 {
					wait := e.probeInterval
					if wait <= 0 {
						wait = 1 * time.Second
					}
					select {
					case <-ctx.Done():
						cleanupReplicas(startedReplicas)
						return ctx.Err()
					case <-time.After(wait):
					}
				}
				inspect, err := e.dockerCli.ContainerInspect(ctx, rName)
				if err != nil {
					lastInspectErr = err
					continue
				}

				if inspect.State != nil {
					stable++
					if inspect.State.Restarting || inspect.RestartCount > restarts {
						stable = 0
					}
					restarts = inspect.RestartCount
					// Two looks are enough, unless it crashed before.
					settled := stable >= composeStableProbes || restarts == 0 && stable > 1
					if !inspect.State.Running && inspect.State.ExitCode != 0 {
						e.sendLastOutput(ctx, rName, sendLog)
						cleanupReplicas(startedReplicas)
						errMsg := fmt.Sprintf("Health check FAILED: container %s exited prematurely with code %d (Error: %s)", rName, inspect.State.ExitCode, inspect.State.Error)
						sendLog("Health check", errMsg, true)
						return fmt.Errorf("container exited prematurely with code %d", inspect.State.ExitCode)
					}
					if inspect.State.OOMKilled {
						cleanupReplicas(startedReplicas)
						errMsg := fmt.Sprintf("Health check FAILED: container %s terminated by OOM killer", rName)
						sendLog("Health check", errMsg, true)
						return fmt.Errorf("container terminated by OOM killer")
					}
					hasHealthProbe := healthConfig != nil
					if inspect.State.Health != nil {
						switch inspect.State.Health.Status {
						case "unhealthy":
							if inspect.State.Restarting {
								break // Docker sets this at every exit; it may still come up
							}
							e.sendLastOutput(ctx, rName, sendLog)
							cleanupReplicas(startedReplicas)
							errMsg := fmt.Sprintf("Health check FAILED: container %s reported unhealthy status", rName)
							sendLog("Health check", errMsg, true)
							return fmt.Errorf("container reported unhealthy status")
						case "healthy":
							healthy = true
						case "starting":
							// Container healthcheck is still warming up; wait for next probe
						default:
							healthy = !hasHealthProbe && inspect.State.Running && settled
						}
					} else if agentProbe != nil && inspect.State.Running {
						// Docker calls a container running while it waits for its next restart.
						lastProbeErr = nil
						if !inspect.State.Restarting {
							lastProbeErr = agentProbe.check(ctx, inspect)
							healthy = lastProbeErr == nil
						}
					} else if !hasHealthProbe && inspect.State.Running {
						healthy = settled
					}

					if healthy {
						break
					}
				}
			}

			if !healthy {
				e.sendLastOutput(ctx, rName, sendLog)
				cleanupReplicas(startedReplicas)
				errMsg := fmt.Sprintf("Health check FAILED: container %s did not become healthy within timeout", rName)
				separator := ": "
				if restarts > 0 {
					errMsg = fmt.Sprintf("Health check FAILED: container %s exited during the health check (restart count %d), see its last output in the log", rName, restarts)
					separator = ". Last check: "
				}
				if lastProbeErr != nil {
					errMsg += separator + lastProbeErr.Error()
				}
				if lastInspectErr != nil {
					errMsg = fmt.Sprintf("Health check FAILED: %v", lastInspectErr)
				}
				sendLog("Health check", errMsg, true)
				return fmt.Errorf("%s", errMsg)
			}

			sendLog("Health check", fmt.Sprintf("Health check passed: container %s is running and stable", rName), false)
		}

		if err := ctx.Err(); err != nil {
			cleanupReplicas(startedReplicas)
			return err
		}
		// Past this point the new revision serves, so a cancel comes too late to stop it.
		ctx = context.WithoutCancel(ctx)

		// Safely promote canonical domain routing ONLY after all replicas pass health check
		if len(canonicalDomains) > 0 {
			canonicalCfg := traefik.RouteConfig{
				ServiceName:     serviceName,
				ConfigName:      serviceName, // writes to <serviceName>.yml
				ContainerName:   replicaNames[0],
				ContainerNames:  replicaNames,
				Domains:         canonicalDomains,
				TargetPort:      targetPort,
				PathRoutes:      pathRoutes,
				Hosts:           hostRoutes,
				EnableTLS:       hasCustomDomain,
				Network:         "tako-network",
				MaintenanceMode: maintenance,
				Auth:            domainAuth,
				RateLimit:       rateLimit,
			}
			touched.Store(true)
			if err := traefik.WriteDynamicConfig(dynamicDir, canonicalCfg); err != nil {
				cleanupReplicas(startedReplicas)
				sendLog("Deploy", fmt.Sprintf("Error: could not write the route: %v", err), true)
				return fmt.Errorf("failed to write route: %w", err)
			}
			sendLog("Deploy", fmt.Sprintf("Canonical domain routing updated to %s", strings.Join(replicaNames, ", ")), false)

			// Allow Traefik dynamic file provider to converge before terminating old containers
			if e.traefikConvergeDelay > 0 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(e.traefikConvergeDelay):
				}
			}
		}
		for _, id := range stoppedPrevious {
			if len(binds) == 0 {
				break // the only copy of its data may be in the old container
			}
			if err := e.dockerCli.ContainerRemove(ctx, id, container.RemoveOptions{Force: true}); err != nil {
				sendLog("Deploy", fmt.Sprintf("Notice: the stopped old container could not be removed: %v", err), false)
			}
		}
	} else {
		sendLog("Deploy", fmt.Sprintf("Container %s registered in orchestrator", strings.Join(replicaNames, ", ")), false)
		sendLog("Health check", "Verifying service container status...", false)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	// Routing already points at replicaNames; drop same-revision containers left over from a
	// different replica count.
	e.removeStaleReplicas(ctx, containerName, replicaNames, sendLog)
	e.removeReplacedRevision(ctx, replacedHosts, replicaNames, serviceName, commit8, dynamicDir, sendLog)

	// Retention Pruning: enforce maximum number of retained preview deployments
	e.pruneOldDeployments(ctx, req, commit8, dynamicDir, sendLog)

	sendLog("Live", fmt.Sprintf("Service %s is live and ready to receive traffic!", serviceName), false)

	return nil
}

// parseDomainAuth reads the basic auth credentials the server sends with a deploy.
func parseDomainAuth(env map[string]string) (traefik.DomainAuth, error) {
	raw := strings.TrimSpace(env["_TAKO_DOMAIN_AUTH"])
	if raw == "" {
		return nil, nil
	}
	var auth traefik.DomainAuth
	if err := json.Unmarshal([]byte(raw), &auth); err != nil {
		return nil, fmt.Errorf("invalid _TAKO_DOMAIN_AUTH: %w", err)
	}
	return auth, nil
}

// parseRateLimit reads the rate limit the server sends with a deploy.
func parseRateLimit(env map[string]string) (traefik.RateLimit, error) {
	var limit traefik.RateLimit
	raw := env["_TAKO_RATE_LIMIT"]
	if raw == "" {
		return limit, nil
	}
	if err := json.Unmarshal([]byte(raw), &limit); err != nil {
		return limit, fmt.Errorf("invalid _TAKO_RATE_LIMIT: %w", err)
	}
	return limit, nil
}

// healthBudget is how long Docker can take to settle on healthy or unhealthy: the initial delay,
// then every retry with its interval and timeout, plus the probe that was running when the delay ended.
func healthBudget(h *container.HealthConfig) time.Duration {
	return h.StartPeriod + time.Duration(h.Retries+1)*(h.Interval+h.Timeout)
}

// buildContainerHealthConfig builds a Docker container HealthConfig using protocol-appropriate
// readiness probes for databases (never HTTP) and HTTP GET probes for application services.
func buildContainerHealthConfig(image string, envVars map[string]string, targetPort int) (*container.HealthConfig, string) {
	interval := 15 * time.Second
	if v, err := strconv.Atoi(envVars["TAKO_HEALTHCHECK_INTERVAL"]); err == nil && v > 0 {
		interval = time.Duration(v) * time.Second
	}
	timeout := 5 * time.Second
	if v, err := strconv.Atoi(envVars["TAKO_HEALTHCHECK_TIMEOUT"]); err == nil && v > 0 {
		timeout = time.Duration(v) * time.Second
	}
	retries := 3
	if v, err := strconv.Atoi(envVars["TAKO_HEALTHCHECK_RETRIES"]); err == nil && v > 0 {
		retries = v
	}
	startPeriod := 5 * time.Second
	if v, err := strconv.Atoi(envVars["TAKO_HEALTHCHECK_INITIAL_DELAY"]); err == nil && v > 0 {
		startPeriod = time.Duration(v) * time.Second
	}
	checkPort := targetPort
	if v, err := strconv.Atoi(envVars["TAKO_HEALTHCHECK_PORT"]); err == nil && v > 0 {
		checkPort = v
	}

	engine := databaseEngine(image, envVars)
	isDatabase := strings.EqualFold(envVars["_TAKO_SERVICE_TYPE"], "database") ||
		strings.EqualFold(envVars["TAKO_SERVICE_TYPE"], "database")

	var dbCmd string
	var dbLabel string
	switch {
	case engine == enginePostgres:
		dbCmd = `pg_isready -U "${POSTGRES_USER:-postgres}" -d "${POSTGRES_DB:-postgres}"`
		dbLabel = "pg_isready"
	case engine == engineMySQL:
		// The MariaDB image has only mariadb-admin since version 11.
		const ping = `ping -h 127.0.0.1 -u root ${MYSQL_ROOT_PASSWORD:+-p"$MYSQL_ROOT_PASSWORD"}`
		dbCmd = "mysqladmin " + ping + " || mariadb-admin " + ping
		dbLabel = "mysqladmin ping"
	case engine == engineRedis:
		if envVars["REDIS_PASSWORD"] != "" {
			dbCmd = `redis-cli -a "$REDIS_PASSWORD" --no-auth-warning ping | grep -q PONG`
		} else {
			dbCmd = `if [ -n "$REDIS_PASSWORD" ]; then redis-cli -a "$REDIS_PASSWORD" --no-auth-warning ping; else redis-cli ping; fi | grep -q PONG`
		}
		dbLabel = "redis-cli ping"
	case engine == engineMongo:
		dbCmd = `mongosh --quiet --eval "db.adminCommand('ping').ok" || mongo --quiet --eval "db.adminCommand('ping').ok"`
		dbLabel = "mongosh ping"
	}
	if isDatabase && engineNamed(image) == "" {
		if checkPort <= 0 {
			checkPort = 5432
		}
		tcp := fmt.Sprintf(`nc -z 127.0.0.1 %d || bash -c "exec 3<>/dev/tcp/127.0.0.1/%d" 2>/dev/null || exit 1`, checkPort, checkPort)
		if dbCmd == "" {
			dbCmd, dbLabel = tcp, fmt.Sprintf("TCP 127.0.0.1:%d", checkPort)
		} else {
			// An image that only speaks the protocol, such as KeyDB, may not have the client.
			dbCmd += " || " + tcp
		}
	}

	if dbCmd != "" {
		return &container.HealthConfig{
			Test:        []string{"CMD-SHELL", dbCmd},
			Interval:    interval,
			Timeout:     timeout,
			Retries:     retries,
			StartPeriod: startPeriod,
		}, fmt.Sprintf("Configured database readiness probe: %s (every %v, retries %d)", dbLabel, interval, retries)
	}

	if healthPath := envVars["TAKO_HEALTHCHECK_PATH"]; healthPath != "" {
		return &container.HealthConfig{
			Test:        []string{"CMD-SHELL", fmt.Sprintf("wget -q -O - http://127.0.0.1:%d%s > /dev/null || curl -f http://127.0.0.1:%d%s > /dev/null || exit 1", checkPort, healthPath, checkPort, healthPath)},
			Interval:    interval,
			Timeout:     timeout,
			Retries:     retries,
			StartPeriod: startPeriod,
		}, fmt.Sprintf("Configured container health probe: GET http://127.0.0.1:%d%s (every %v, retries %d)", checkPort, healthPath, interval, retries)
	}

	return nil, ""
}

func isDatabaseWorkload(image string, envVars map[string]string) bool {
	if strings.EqualFold(envVars["_TAKO_SERVICE_TYPE"], "database") ||
		strings.EqualFold(envVars["TAKO_SERVICE_TYPE"], "database") {
		return true
	}
	return engineNamed(image) != ""
}

// resolveHostBindIP determines whether and on which host interface to bind a container port.
// Database services bind to 127.0.0.1 by default and only expose on 0.0.0.0 when publishToHost
// is explicitly opted in.
func resolveHostBindIP(image string, envVars map[string]string, publishToHost bool) (string, bool) {
	if publishToHost {
		return "0.0.0.0", true
	}
	if isDatabaseWorkload(image, envVars) {
		return "127.0.0.1", true
	}
	return "", false
}

// buildDatabaseContainerCmd returns engine-specific command arguments (such as Redis --requirepass).
func buildDatabaseContainerCmd(image string, envVars map[string]string) []string {
	if engineNamed(image) == engineRedis {
		if pass := strings.TrimSpace(envVars["REDIS_PASSWORD"]); pass != "" {
			return []string{"redis-server", "--requirepass", pass}
		}
	}
	return nil
}

func parseDesiredReplicas(envVars map[string]string) int {
	if raw := strings.TrimSpace(envVars["_TAKO_REPLICAS"]); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			if n < 1 {
				return 1
			}
			if n > 20 {
				return 20
			}
			return n
		}
	}
	return 1
}

type portMappingSpec struct {
	HostPort      int    `json:"hostPort"`
	ContainerPort int    `json:"containerPort"`
	Protocol      string `json:"protocol"`
	HostIP        string `json:"hostIp,omitempty"`
}

// buildContainerPorts builds ExposedPorts and HostConfig.PortBindings from explicit
// TCP/UDP portMappings (_TAKO_PORT_MAPPINGS) plus default publishToHost/DB host binding.
func buildContainerPorts(targetImage string, envVars map[string]string, targetPort int, publishToHost bool) (nat.PortSet, nat.PortMap, []int, []string) {
	exposedPorts := make(nat.PortSet)
	portBindings := make(nat.PortMap)
	var releasePorts []int
	seenRelease := make(map[int]bool)
	var logs []string

	addRelease := func(hp int) {
		if hp > 0 && !seenRelease[hp] {
			seenRelease[hp] = true
			releasePorts = append(releasePorts, hp)
		}
	}

	if raw := strings.TrimSpace(envVars["_TAKO_PORT_MAPPINGS"]); raw != "" && raw != "[]" {
		var mappings []portMappingSpec
		if err := json.Unmarshal([]byte(raw), &mappings); err == nil {
			for _, m := range mappings {
				if m.HostPort < 1 || m.HostPort > 65535 || m.ContainerPort < 1 || m.ContainerPort > 65535 {
					continue
				}
				proto := strings.ToLower(strings.TrimSpace(m.Protocol))
				if proto != "udp" {
					proto = "tcp"
				}
				hostIP := strings.TrimSpace(m.HostIP)
				if hostIP == "" {
					hostIP = "0.0.0.0"
				}
				portKey, err := nat.NewPort(proto, strconv.Itoa(m.ContainerPort))
				if err != nil {
					continue
				}
				exposedPorts[portKey] = struct{}{}
				portBindings[portKey] = append(portBindings[portKey], nat.PortBinding{
					HostIP:   hostIP,
					HostPort: strconv.Itoa(m.HostPort),
				})
				addRelease(m.HostPort)
				logs = append(logs, fmt.Sprintf("Publishing host port %s:%d -> %d/%s", hostIP, m.HostPort, m.ContainerPort, proto))
			}
		}
	}

	if hostBindIP, shouldBind := resolveHostBindIP(targetImage, envVars, publishToHost); shouldBind && targetPort > 0 {
		portKey := nat.Port(fmt.Sprintf("%d/tcp", targetPort))
		if _, alreadyBound := portBindings[portKey]; !alreadyBound {
			exposedPorts[portKey] = struct{}{}
			portBindings[portKey] = []nat.PortBinding{
				{
					HostIP:   hostBindIP,
					HostPort: fmt.Sprintf("%d", targetPort),
				},
			}
			addRelease(targetPort)
			logs = append(logs, fmt.Sprintf("Publishing host port %s:%d -> %d/tcp", hostBindIP, targetPort, targetPort))
		}
	}

	return exposedPorts, portBindings, releasePorts, logs
}

type volumeMountSpec struct {
	Type     string `json:"type"`
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"readOnly,omitempty"`
}

// buildContainerBinds assembles Docker HostConfig.Binds from explicit service volume mounts
// (_TAKO_VOLUMES) and engine-default database data volumes without duplicating explicit targets.
// anonymousVolumes are the ones the current container of a database uses, by mount path.
func buildContainerBinds(serviceName, targetImage string, envVars map[string]string, pgData string, anonymousVolumes map[string]string) []string {
	var binds []string
	declaredTargets := make(map[string]bool)

	if raw := strings.TrimSpace(envVars["_TAKO_VOLUMES"]); raw != "" && raw != "[]" {
		var specs []volumeMountSpec
		if err := json.Unmarshal([]byte(raw), &specs); err == nil {
			for _, v := range specs {
				src := strings.TrimSpace(v.Source)
				dst := strings.TrimSpace(v.Target)
				if src == "" || dst == "" {
					continue
				}
				cleanDst := filepath.Clean(dst)
				if declaredTargets[cleanDst] {
					continue
				}
				declaredTargets[cleanDst] = true
				bind := fmt.Sprintf("%s:%s", src, dst)
				if v.ReadOnly {
					bind += ":ro"
				}
				binds = append(binds, bind)
			}
		}
	}

	for _, target := range slices.Sorted(maps.Keys(anonymousVolumes)) {
		if !declaredTargets[target] {
			declaredTargets[target] = true
			binds = append(binds, fmt.Sprintf("%s:%s", anonymousVolumes[target], target))
		}
	}
	if target := databaseDataTarget(databaseEngine(targetImage, envVars), pgData); target != "" && !declaredTargets[target] {
		binds = append(binds, fmt.Sprintf("%s:%s", dataVolumeName(serviceName), target))
	}

	return binds
}

func isPortConflict(err error) bool {
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "port is already allocated") || strings.Contains(m, "address already in use")
}

func countBindings(m nat.PortMap) int {
	n := 0
	for _, b := range m {
		n += len(b)
	}
	return n
}

var conflictHostPortRe = regexp.MustCompile(`(?:Bind for|listen (?:tcp|udp)[46]?|bind:?)[^\n]*?:(\d+)\b`)

// dropConflictingBinding returns a copy of bindings without the host port named in a Docker
// "port is already allocated" error, plus a description of what was dropped. If the error does
// not name a port, every binding is dropped (the pre-existing behaviour) and reported as such.
func dropConflictingBinding(bindings nat.PortMap, errMsg string) (nat.PortMap, []string) {
	out := make(nat.PortMap, len(bindings))
	var dropped []string
	if m := conflictHostPortRe.FindStringSubmatch(errMsg); m != nil {
		for port, bs := range bindings {
			for _, b := range bs {
				if b.HostPort == m[1] {
					dropped = append(dropped, fmt.Sprintf("%s:%s->%s", b.HostIP, b.HostPort, port))
					continue
				}
				out[port] = append(out[port], b)
			}
		}
		if len(dropped) > 0 {
			return out, dropped
		}
	}
	for port, bs := range bindings {
		for _, b := range bs {
			dropped = append(dropped, fmt.Sprintf("%s:%s->%s", b.HostIP, b.HostPort, port))
		}
	}
	return nat.PortMap{}, dropped
}

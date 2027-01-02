// Package fugu runs Fugu and its CrowdSec engine on this node, and carries the policy to Fugu and
// Fugu's log to the master. It does not interpret the settings in either.
package fugu

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gettako.dev/tako/agent/internal/traefik"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/client"
	"github.com/docker/docker/errdefs"
	"github.com/docker/docker/pkg/stdcopy"
)

// ActionPrefix identifies the ContainerAction that carries a Request.
const ActionPrefix = "fugu:"

const (
	proxyName    = "tako-fugu"
	engineName   = "tako-fugu-crowdsec"
	proxyVolume  = "tako-fugu-policy"
	engineVolume = "tako-fugu-crowdsec" // of installations from before 2026-12-28
	nextProxy    = proxyName + "-next"  // one that is about to take over
	// The names of an engine that is about to take over, and of the one it takes over from.
	nextEngine   = engineName + "-next"
	formerEngine = engineName + "-former"
	networkName  = "tako-network"
	specLabel    = "tako.fugu.spec"
	policyDir    = "/etc/fugu"
)

// What CrowdSec needs to work with Fugu. The image is CrowdSec's own, straight from them, and Tako
// only copies these files into the container. fugu.yaml and many-fields.yaml come from gettako/fugu.
//
//go:embed crowdsec
var engineFiles embed.FS

// Where each file goes in the container.
var enginePaths = map[string]string{
	"fugu.yaml":        "etc/crowdsec/appsec-configs/fugu.yaml",
	"many-fields.yaml": "etc/crowdsec/appsec-configs/many-fields.yaml",
	"standard.yaml":    "etc/crowdsec/acquis.d/standard.yaml",
	"strict.yaml":      "fugu/strict.yaml",
	"start.sh":         "fugu/start.sh",
}

// How long each step may take. Variables for tests.
var (
	// The engine downloads its rules at the first start.
	engineStart = 3 * time.Minute
	proxyStart  = 20 * time.Second
	policyWait  = 10 * time.Second
	// Traefik takes a change of its files at most every 2 seconds.
	traefikReads = 5 * time.Second
)

// The most memory each may use, in MB. Measured under a flood of large bodies: docs/TESTING.md in
// gettako/fugu. Beyond it the container starts again instead of taking the memory of the services.
const (
	proxyMemory        = 1024
	engineMemory       = 512
	engineMemoryStrict = 768
)

// Request is what the master wants this node to run.
type Request struct {
	Remove bool `json:"remove,omitempty"`
	// Purge also removes the volumes, the images and what is kept beside them.
	Purge       bool   `json:"purge,omitempty"`
	Image       string `json:"image"`
	EngineImage string `json:"engineImage"`
	// Strict adds the engine's second listener, which needs more memory.
	Strict   bool   `json:"strict"`
	Revision uint64 `json:"revision"`
	// Policy is Fugu's complete policy file.
	Policy     json.RawMessage    `json:"policy"`
	Protection traefik.Protection `json:"protection"`
}

// Result names the services whose routes the master has to send again.
type Result struct {
	Stale []string `json:"stale"`
}

// Owns says whether a container is one of Fugu.
func Owns(name string) bool {
	return slices.Contains([]string{proxyName, nextProxy, engineName, nextEngine, formerEngine, proName}, name)
}

// Exec runs a command in a container and returns what it printed and its exit code.
type Exec func(ctx context.Context, name, cmd string) (string, int, error)

// Manager keeps the two containers as the master wants them.
type Manager struct {
	docker      *client.Client
	exec        Exec
	stateDir    string // the key, the last request and policy, and how far the log was read
	dynamicDir  string
	mu          sync.Mutex
	log         logQueue
	rules       atomic.Pointer[Rules]
	updateTried time.Time // only for Update
}

func New(docker *client.Client, exec Exec, stateDir, dynamicDir string) *Manager {
	m := &Manager{docker: docker, exec: exec, stateDir: stateDir, dynamicDir: dynamicDir}
	m.log.init(filepath.Join(stateDir, "log-read"))
	return m
}

// Handle carries out the action and returns what the master should read.
func (m *Manager) Handle(ctx context.Context, payload string) (string, error) {
	var req Request
	if err := json.Unmarshal([]byte(payload), &req); err != nil {
		return "", errors.New("invalid fugu payload")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	do := m.apply
	if req.Remove {
		do = m.remove
	}
	stale, err := do(ctx, req)
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(Result{Stale: stale})
	return string(out), err
}

// apply has the new policy in force before any route can lead to it.
func (m *Manager) apply(ctx context.Context, req Request) ([]string, error) {
	if err := os.MkdirAll(m.stateDir, 0o700); err != nil {
		return nil, err
	}
	key, err := m.key()
	if err != nil {
		return nil, err
	}
	// Both before anything starts, so a failure here changes nothing.
	if err := m.pull(ctx, req.EngineImage); err != nil {
		return nil, fmt.Errorf("CrowdSec: %w", err)
	}
	if err := m.pull(ctx, req.Image); err != nil {
		return nil, fmt.Errorf("Fugu: %w", err)
	}
	engine := func() error {
		if err := m.runEngine(ctx, req, key); err != nil {
			return fmt.Errorf("CrowdSec: %w", err)
		}
		return nil
	}
	proxy := func() error {
		if err := m.runProxy(ctx, req, key); err != nil {
			return fmt.Errorf("Fugu: %w", err)
		}
		return nil
	}
	// Fugu must never ask for the strict profile while the engine does not have it.
	steps := []func() error{proxy, engine}
	if req.Strict {
		steps = []func() error{engine, proxy}
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return nil, err
		}
	}
	if err := m.leadTo(proxyName); err != nil {
		return nil, err
	}
	if err := traefik.SetProtection(m.dynamicDir, req.Protection); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if err := writeFile(m.requestPath(), raw); err != nil {
		return nil, err
	}
	return traefik.StaleRoutes(m.dynamicDir)
}

func (m *Manager) requestPath() string { return filepath.Join(m.stateDir, "request.json") }

// last returns the request in force, and false when Fugu is not installed.
func (m *Manager) last() (req Request, ok bool, err error) {
	raw, err := os.ReadFile(m.requestPath())
	if errors.Is(err, os.ErrNotExist) {
		return req, false, nil
	}
	if err != nil {
		return req, false, err
	}
	return req, true, json.Unmarshal(raw, &req)
}

// Repair brings back what stopped or is gone, also while the master is away. Docker itself only
// starts a container again that crashed.
func (m *Manager) Repair(ctx context.Context) error {
	if !m.mu.TryLock() {
		return nil // the master's request or the new rules come first
	}
	defer m.mu.Unlock()
	req, ok, err := m.last()
	if err != nil || !ok {
		return err
	}
	all, err := m.docker.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil || Status(all) == "running" {
		return err
	}
	_, err = m.apply(ctx, req)
	return err
}

// remove leaves everything running while a route still leads through Fugu, because that service
// would go down. It returns those services.
func (m *Manager) remove(ctx context.Context, req Request) ([]string, error) {
	if err := traefik.SetProtection(m.dynamicDir, nil); err != nil {
		return nil, err
	}
	if stale, err := traefik.StaleRoutes(m.dynamicDir); err != nil || len(stale) > 0 {
		return stale, err
	}
	if err := os.Remove(m.requestPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	// Traefik may not have read the last routes yet. A clean stop gives it the time.
	if err := m.docker.ContainerStop(ctx, proxyName, container.StopOptions{}); err != nil && !client.IsErrNotFound(err) {
		return nil, err
	}
	if err := traefik.WriteFuguConfig(m.dynamicDir, ""); err != nil {
		return nil, err
	}
	if err := m.discard(ctx, proxyName, nextProxy, engineName, nextEngine, formerEngine); err != nil {
		return nil, err
	}
	if isNightly(req.Image) { // so that the next installation gets the newest
		if _, err := m.docker.ImageRemove(ctx, req.Image, image.RemoveOptions{PruneChildren: true}); err != nil && !client.IsErrNotFound(err) && !errdefs.IsConflict(err) {
			return nil, err
		}
	}
	if !req.Purge {
		return nil, nil
	}
	for _, ref := range []string{req.Image, req.EngineImage} {
		_, err := m.docker.ImageRemove(ctx, ref, image.RemoveOptions{PruneChildren: true})
		if err != nil && !client.IsErrNotFound(err) && !errdefs.IsConflict(err) { // a conflict: someone else uses it
			return nil, err
		}
	}
	for _, name := range []string{proxyVolume, engineVolume} {
		if err := m.docker.VolumeRemove(ctx, name, false); err != nil && !client.IsErrNotFound(err) {
			return nil, err
		}
	}
	return nil, os.RemoveAll(m.stateDir)
}

// key is what lets Fugu, and nothing else on the network, ask the engine.
func (m *Manager) key() (string, error) {
	path := filepath.Join(m.stateDir, "key")
	raw, err := os.ReadFile(path)
	if err == nil && len(raw) == 64 {
		return string(raw), nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	key := hex.EncodeToString(random)
	return key, writeFile(path, []byte(key))
}

// discard removes these containers with the volumes that are only theirs. They may be gone already.
func (m *Manager) discard(ctx context.Context, names ...string) error {
	for _, name := range names {
		if err := m.docker.ContainerRemove(ctx, name, container.RemoveOptions{Force: true, RemoveVolumes: true}); err != nil && !client.IsErrNotFound(err) {
			return err
		}
	}
	return nil
}

// runEngine has the engine run as the request needs it. When that takes another container, the old
// one answers until the new one is ready, so that no request passes unchecked.
func (m *Manager) runEngine(ctx context.Context, req Request, key string) error {
	memory := int64(engineMemory)
	if req.Strict {
		memory = engineMemoryStrict
	}
	files, err := engineTar()
	if err != nil {
		return err
	}
	sum := sha256.Sum256(files)
	spec := container.Config{Image: req.EngineImage, Entrypoint: []string{"/bin/bash", "/fugu/start.sh"}, Env: []string{
		"BOUNCER_KEY_fugu=" + key,
		fmt.Sprintf("FUGU_STRICT=%v", req.Strict),
		// CrowdSec is written in Go and only cleans up early when it knows its limit.
		fmt.Sprintf("GOMEMLIMIT=%dMiB", memory*78/100),
		// Other files need a new container.
		"FUGU_FILES=" + hex.EncodeToString(sum[:8]),
	}}
	host, err := m.plan(ctx, engineName, &spec, "", memory)
	if err != nil {
		return err
	}
	// The agent may have stopped in the middle of an earlier change.
	if err := m.discard(ctx, nextEngine, formerEngine); err != nil {
		return err
	}
	old, err := m.docker.ContainerInspect(ctx, engineName)
	if err != nil && !client.IsErrNotFound(err) {
		return err
	}
	if err == nil && old.Config.Labels[specLabel] == spec.Labels[specLabel] {
		if !old.State.Running || old.State.Restarting {
			if err := m.docker.ContainerRestart(ctx, engineName, container.StopOptions{}); err != nil {
				return err
			}
		}
		return m.engineReady(ctx, engineName, req.Strict)
	}

	rules, err := m.startNext(ctx, spec, host, files, req.Strict)
	if err == nil {
		err = m.takeOver(ctx)
	}
	if err != nil {
		return errors.Join(err, m.discard(context.WithoutCancel(ctx), nextEngine))
	}
	return m.keepRules(rules)
}

// startNext returns once the next engine has the newest rules and answers. Without new rules it
// goes on with those of its image, as the daily look for them does.
func (m *Manager) startNext(ctx context.Context, spec container.Config, host *container.HostConfig, files []byte, strict bool) (Rules, error) {
	if err := m.create(ctx, nextEngine, spec, host, func() error {
		return m.docker.CopyToContainer(ctx, nextEngine, "/", bytes.NewReader(files), container.CopyToContainerOptions{})
	}); err != nil {
		return Rules{}, err
	}
	if err := m.engineReady(ctx, nextEngine, strict); err != nil {
		return Rules{}, err
	}
	info, err := m.docker.ContainerInspect(ctx, nextEngine)
	if err != nil {
		return Rules{}, err
	}
	rules := m.lookForRules(ctx, nextEngine, Rules{Engine: info.ID}, strict)
	return rules, m.engineReady(ctx, nextEngine, strict)
}

// takeOver gives the next engine the name that Fugu asks for, and then stops the old one.
func (m *Manager) takeOver(ctx context.Context) error {
	ctx = context.WithoutCancel(ctx) // no stop halfway
	// Both answer to the name before the old one loses it. Otherwise nobody does for a moment, and
	// after three failures Fugu does not ask for a whole second.
	if err := m.docker.NetworkDisconnect(ctx, networkName, nextEngine, false); err != nil {
		return err
	}
	if err := m.docker.NetworkConnect(ctx, networkName, nextEngine, &network.EndpointSettings{Aliases: []string{engineName}}); err != nil {
		return err
	}
	err := m.docker.ContainerRename(ctx, engineName, formerEngine)
	if err != nil && !client.IsErrNotFound(err) {
		return err
	}
	replaces := err == nil
	if err := m.docker.ContainerRename(ctx, nextEngine, engineName); err != nil {
		if replaces {
			err = errors.Join(err, m.docker.ContainerRename(ctx, formerEngine, engineName))
		}
		return err
	}
	if !replaces {
		return nil
	}
	// A clean stop lets it answer what it was asked.
	if err := m.docker.ContainerStop(ctx, formerEngine, container.StopOptions{}); err != nil {
		return err
	}
	if err := m.discard(ctx, formerEngine); err != nil {
		return err
	}
	// Only the first time after an update from such an installation.
	if err := m.docker.VolumeRemove(ctx, engineVolume, false); err != nil && !client.IsErrNotFound(err) {
		return err
	}
	return nil
}

// engineTar holds the files of the engine at their places.
func engineTar() ([]byte, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, name := range slices.Sorted(maps.Keys(enginePaths)) {
		raw, err := engineFiles.ReadFile("crowdsec/" + name)
		if err != nil {
			return nil, err
		}
		if err := tw.WriteHeader(&tar.Header{Name: enginePaths[name], Mode: 0o644, Size: int64(len(raw))}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(raw); err != nil {
			return nil, err
		}
	}
	err := tw.Close()
	return buf.Bytes(), err
}

func (m *Manager) engineReady(ctx context.Context, name string, strict bool) error {
	ports := []string{"7422"}
	if strict {
		ports = append(ports, "7423")
	}
	return m.wait(ctx, name, engineStart, func(ip string) error {
		for _, port := range ports {
			conn, err := net.DialTimeout("tcp", net.JoinHostPort(ip, port), time.Second)
			if err != nil {
				return err
			}
			_ = conn.Close()
		}
		return nil
	})
}

func (m *Manager) runProxy(ctx context.Context, req Request, key string) error {
	spec := container.Config{Image: req.Image, Env: []string{
		"FUGU_APPSEC_URL=http://" + engineName + ":7422/",
		"FUGU_APPSEC_STRICT_URL=http://" + engineName + ":7423/",
		"FUGU_APPSEC_KEY=" + key,
	}}
	saved := filepath.Join(m.stateDir, "policy.json")
	before, err := os.ReadFile(saved)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	const volume = proxyVolume + ":" + policyDir
	host, err := m.plan(ctx, proxyName, &spec, volume, proxyMemory)
	if err != nil {
		return err
	}
	// The agent may have stopped in the middle of an earlier change.
	if _, err := m.docker.ContainerInspect(ctx, nextProxy); err == nil {
		if err := m.leadTo(proxyName); err != nil {
			return err
		}
		if err := m.discard(ctx, nextProxy); err != nil {
			return err
		}
	} else if !client.IsErrNotFound(err) {
		return err
	}
	old, err := m.docker.ContainerInspect(ctx, proxyName)
	if err != nil && !client.IsErrNotFound(err) {
		return err
	}
	if err == nil && old.Config.Labels[specLabel] != spec.Labels[specLabel] {
		if err := m.replaceProxy(ctx, spec, host, req.Policy, before); err != nil {
			return err
		}
		return writeFile(saved, req.Policy)
	}
	started, err := m.ensure(ctx, proxyName, spec, volume, proxyMemory, func() error {
		return m.copyPolicy(ctx, proxyName, req.Policy)
	})
	if err != nil {
		return err
	}
	if started {
		if err := m.wait(ctx, proxyName, proxyStart, healthy); err != nil {
			// It does not start with a policy it refuses, so the old one has to come back.
			why := m.lastLine(ctx, proxyName)
			if before != nil && m.copyPolicy(ctx, proxyName, before) == nil {
				_ = m.docker.ContainerRestart(ctx, proxyName, container.StopOptions{})
			}
			return fmt.Errorf("%w. %s", err, why)
		}
	} else if !bytes.Equal(before, req.Policy) {
		if err := m.reload(ctx, req, before); err != nil {
			return err
		}
	}
	return writeFile(saved, req.Policy)
}

// leadTo has Traefik send the requests of protected services to this host.
func (m *Manager) leadTo(host string) error {
	return traefik.WriteFuguConfig(m.dynamicDir, "http://"+host+":8480")
}

// replaceProxy starts another Fugu beside the old one, which goes on until Traefik uses the new one.
// So no request is lost or passes unchecked.
func (m *Manager) replaceProxy(ctx context.Context, spec container.Config, host *container.HostConfig, policy, before []byte) error {
	// Traefik keeps its connections to a host open. Only another name leads it away from the old one.
	alias := proxyName + "-" + spec.Labels[specLabel][:12]
	err := m.create(ctx, nextProxy, spec, host, func() error {
		return m.copyPolicy(ctx, nextProxy, policy)
	}, alias)
	if err == nil {
		if err = m.wait(ctx, nextProxy, proxyStart, healthy); err != nil {
			err = fmt.Errorf("%w. %s", err, m.lastLine(ctx, nextProxy))
		}
	}
	if err != nil {
		ctx = context.WithoutCancel(ctx)
		if before != nil { // both read the same file
			err = errors.Join(err, m.copyPolicy(ctx, proxyName, before))
		}
		return errors.Join(err, m.discard(ctx, nextProxy))
	}

	ctx = context.WithoutCancel(ctx) // no stop halfway
	if err := m.leadTo(alias); err != nil {
		return err
	}
	time.Sleep(traefikReads)
	// A clean stop lets it answer what it was asked.
	if err := m.docker.ContainerStop(ctx, proxyName, container.StopOptions{}); err != nil {
		return err
	}
	if err := m.discard(ctx, proxyName); err != nil {
		return err
	}
	if err := m.docker.ContainerRename(ctx, nextProxy, proxyName); err != nil {
		return err
	}
	return m.leadTo(proxyName)
}

// reload puts the new policy in force, or the old file back.
func (m *Manager) reload(ctx context.Context, req Request, before []byte) error {
	since := time.Now()
	err := m.copyPolicy(ctx, proxyName, req.Policy)
	if err == nil {
		err = m.docker.ContainerKill(ctx, proxyName, "SIGHUP")
	}
	if err == nil {
		if err = m.answer(ctx, since, req.Revision); err == nil {
			return nil
		}
	}
	if before != nil {
		// Fugu may have applied it without the answer arriving, so it reads the old one again.
		ctx = context.WithoutCancel(ctx)
		if back := m.copyPolicy(ctx, proxyName, before); back != nil {
			return fmt.Errorf("%w, and the old policy could not be put back: %w", err, back)
		}
		_ = m.docker.ContainerKill(ctx, proxyName, "SIGHUP")
	}
	return err
}

// answer waits for the line in which Fugu says whether it took the policy.
func (m *Manager) answer(ctx context.Context, since time.Time, revision uint64) error {
	ctx, cancel := context.WithTimeout(ctx, policyWait)
	defer cancel()
	err := m.lines(ctx, since, func(_, line string) error {
		var e struct{ Action, Detail string }
		if json.Unmarshal([]byte(line), &e) != nil {
			return nil
		}
		switch {
		case e.Action == "policy_applied" && e.Detail == fmt.Sprintf("revision %d", revision):
			return errDone
		case e.Action == "policy_refused":
			return errors.New(e.Detail)
		}
		return nil
	})
	if errors.Is(err, errDone) {
		return nil
	}
	if ctx.Err() != nil || err == nil {
		return errors.New("it did not say whether it took the policy")
	}
	return fmt.Errorf("the policy was refused: %w", err)
}

// plan completes the spec with its label, and returns how the container is run.
func (m *Manager) plan(ctx context.Context, name string, spec *container.Config, volume string, memoryMB int64) (*container.HostConfig, error) {
	if err := m.pull(ctx, spec.Image); err != nil {
		return nil, err
	}
	img, err := m.docker.ImageInspect(ctx, spec.Image)
	if err != nil {
		return nil, err
	}
	host := &container.HostConfig{
		RestartPolicy:  container.RestartPolicy{Name: container.RestartPolicyUnlessStopped},
		LogConfig:      container.LogConfig{Type: "json-file", Config: map[string]string{"max-size": "10m", "max-file": "3"}},
		ReadonlyRootfs: name != engineName,
		CapDrop:        []string{"ALL"},
		SecurityOpt:    []string{"no-new-privileges"},
		Resources: container.Resources{
			Memory: memoryMB << 20, MemorySwap: memoryMB << 20,
			// A request through Fugu takes two. The usual 1024 are gone at about 500 visitors at once.
			Ulimits: []*container.Ulimit{{Name: "nofile", Soft: 65536, Hard: 65536}},
		},
	}
	if volume != "" {
		host.Binds = []string{volume}
	} else {
		// A volume of the engine's container alone, because two run while one takes over. It holds
		// nothing to keep: the engine is told the key at each start.
		host.Mounts = []mount.Mount{{Type: mount.TypeVolume, Target: "/var/lib/crowdsec/data"}}
	}
	// The ID, because a tag can come to mean another image.
	raw, err := json.Marshal([]any{spec.Env, spec.Entrypoint, img.ID, host})
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	spec.Labels = map[string]string{specLabel: hex.EncodeToString(sum[:])}
	return host, nil
}

// ensure has the container run with exactly this spec. before runs ahead of its start. It reports
// whether the container was started now.
func (m *Manager) ensure(ctx context.Context, name string, spec container.Config, volume string, memoryMB int64, before func() error) (bool, error) {
	host, err := m.plan(ctx, name, &spec, volume, memoryMB)
	if err != nil {
		return false, err
	}
	old, err := m.docker.ContainerInspect(ctx, name)
	switch {
	case client.IsErrNotFound(err):
	case err != nil:
		return false, err
	case old.Config.Labels[specLabel] == spec.Labels[specLabel]:
		if old.State.Running && !old.State.Restarting {
			return false, nil
		}
		if before != nil {
			if err := before(); err != nil {
				return false, err
			}
		}
		return true, m.docker.ContainerRestart(ctx, name, container.StopOptions{})
	default:
		if err := m.docker.ContainerStop(ctx, name, container.StopOptions{}); err != nil {
			return false, err
		}
		if err := m.docker.ContainerRemove(ctx, name, container.RemoveOptions{Force: true}); err != nil {
			return false, err
		}
	}
	return true, m.create(ctx, name, spec, host, before)
}

// create starts a new container, which also answers to the aliases. before runs ahead of the start.
func (m *Manager) create(ctx context.Context, name string, spec container.Config, host *container.HostConfig, before func() error, aliases ...string) error {
	nets := &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{networkName: {Aliases: aliases}}}
	if _, err := m.docker.ContainerCreate(ctx, &spec, host, nets, nil, name); err != nil {
		return err
	}
	if before != nil {
		if err := before(); err != nil {
			return err
		}
	}
	return m.docker.ContainerStart(ctx, name, container.StartOptions{})
}

func (m *Manager) pull(ctx context.Context, ref string) error {
	if _, err := m.docker.ImageInspect(ctx, ref); err == nil || !client.IsErrNotFound(err) {
		return err
	}
	return m.download(ctx, ref)
}

// download also replaces an image whose tag moved on.
func (m *Manager) download(ctx context.Context, ref string) error {
	rc, err := m.docker.ImagePull(ctx, ref, image.PullOptions{})
	if err != nil {
		return fmt.Errorf("could not download %s: %w", ref, err)
	}
	defer rc.Close()
	if err := streamError(rc); err != nil {
		return fmt.Errorf("could not download %s: %w", ref, err)
	}
	return nil
}

// streamError reads what Docker says to the end. A failure in the middle is only told in there.
func streamError(r io.Reader) error {
	dec := json.NewDecoder(r)
	for {
		var msg struct{ Error string }
		if err := dec.Decode(&msg); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		if msg.Error != "" {
			return errors.New(msg.Error)
		}
	}
}

func (m *Manager) copyPolicy(ctx context.Context, name string, policy []byte) error {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&tar.Header{Name: "policy.json", Mode: 0o644, Size: int64(len(policy))}); err != nil {
		return err
	}
	if _, err := tw.Write(policy); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return m.docker.CopyToContainer(ctx, name, policyDir, &buf, container.CopyToContainerOptions{})
}

// wait asks ready until it agrees, or the container has stopped.
func (m *Manager) wait(ctx context.Context, name string, limit time.Duration, ready func(ip string) error) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	for {
		info, err := m.docker.ContainerInspect(ctx, name)
		if err == nil {
			if info.RestartCount > 2 || info.State.Status == container.StateExited {
				return errors.New("it stops right after the start")
			}
			if ip := address(info); ip != "" {
				if err = ready(ip); err == nil {
					return nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("it was not ready within %v", limit)
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func address(info types.ContainerJSON) string {
	if info.NetworkSettings == nil || info.NetworkSettings.Networks[networkName] == nil {
		return ""
	}
	return info.NetworkSettings.Networks[networkName].IPAddress
}

func healthy(ip string) error {
	return healthyAt("http://" + net.JoinHostPort(ip, "8480") + "/healthz")
}

var errDone = errors.New("done")

// lines calls f with the time and text of each line of Fugu's log, until f returns an error.
func (m *Manager) lines(ctx context.Context, since time.Time, f func(at, line string) error) error {
	opts := container.LogsOptions{ShowStdout: true, ShowStderr: true, Follow: true, Timestamps: true}
	if !since.IsZero() {
		opts.Since = since.UTC().Format(time.RFC3339Nano)
	}
	rc, err := m.docker.ContainerLogs(ctx, proxyName, opts)
	if err != nil {
		return err
	}
	defer rc.Close()
	pr, pw := io.Pipe()
	defer pr.Close()
	go func() {
		_, err := stdcopy.StdCopy(pw, pw, rc)
		_ = pw.CloseWithError(err)
	}()
	scan := bufio.NewScanner(pr)
	scan.Buffer(nil, maxLine)
	for scan.Scan() {
		at, line, _ := strings.Cut(scan.Text(), " ")
		if err := f(at, line); err != nil {
			return err
		}
	}
	return scan.Err()
}

// lastLine is what this Fugu said before it stopped.
func (m *Manager) lastLine(ctx context.Context, name string) string {
	rc, err := m.docker.ContainerLogs(ctx, name, container.LogsOptions{ShowStderr: true, Tail: "1"})
	if err != nil {
		return ""
	}
	defer rc.Close()
	var out bytes.Buffer
	_, _ = stdcopy.StdCopy(&out, &out, rc)
	return strings.TrimSpace(out.String())
}

// Status says how Fugu runs here, for the heartbeat: "" when it is not installed, "running", or
// which part is not.
func Status(all []types.Container) string {
	state := map[string]string{}
	for _, c := range all {
		for _, n := range c.Names {
			state[strings.TrimPrefix(n, "/")] = c.State
		}
	}
	proxy, engine := state[proxyName], state[engineName]
	switch {
	case proxy == "" && engine == "":
		return ""
	case proxy != "running":
		return "fugu is not running"
	case engine != "running":
		return "crowdsec is not running"
	}
	return "running"
}

func writeFile(path string, content []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, content, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

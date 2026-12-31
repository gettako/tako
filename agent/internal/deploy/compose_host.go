package deploy

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/client"
	"gopkg.in/yaml.v3"
)

const (
	// oldComposeDir is where agents up to v0.6.5 kept the stacks. It was inside their container, so
	// for a relative bind mount Docker used the folder of this name on the host, in /tmp.
	oldComposeDir = "/tmp/tako-compose"
	// movedMarker is in the folder of a stack that no longer uses oldComposeDir.
	movedMarker = ".tako-moved"
	fromTmpDir  = ".tako-from-tmp"
)

// ownFiles are the files that Tako itself keeps in the folder of a stack.
var ownFiles = []string{"compose.yml", ".env", movedMarker, fromTmpDir, "src"}

type sendLogFunc func(step, msg string, isError bool)

// hostComposeDir returns the path of base on the host, made usable in this container as well.
// Compose turns "./data" into an absolute path and Docker looks for that path on the host, so both
// have to see the stack under one path (#493). image is the image of this container, or empty when
// the agent does not run in one.
func (e *Executor) hostComposeDir(ctx context.Context, base string) (dir, image string, err error) {
	if e.dockerCli == nil {
		return base, "", nil
	}
	hostname, err := os.Hostname()
	if err != nil {
		return "", "", err
	}
	self, err := e.dockerCli.ContainerInspect(ctx, hostname)
	if client.IsErrNotFound(err) {
		return base, "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("finding the folder of the stacks on the host failed: %w", err)
	}
	dest := ""
	for _, m := range self.Mounts {
		rel, relErr := filepath.Rel(m.Destination, base)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, "../") || len(m.Destination) <= len(dest) {
			continue
		}
		dest, dir = m.Destination, filepath.Join(m.Source, rel)
	}
	if dir == "" || dir == base {
		return base, "", nil
	}
	if self.ContainerJSONBase != nil {
		image = self.Image
	}
	if target, linkErr := os.Readlink(dir); linkErr == nil && target == base {
		return dir, image, nil
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return "", "", err
	}
	if err := os.Symlink(base, dir); err != nil {
		return "", "", fmt.Errorf("making the folder of the stacks reachable under its host path failed: %w", err)
	}
	return dir, image, nil
}

// tmpMove is the data of a stack on its way to where its compose file looks for it now. What was in
// oldComposeDir is copied, and the original stays there.
type tmpMove struct {
	e          *Executor
	projectDir string
	stopped    []string // containers of the running stack, stopped for the copy
	moved      []string
	swapped    [][2]string // see moveIntoCheckout
}

// moveFromTmp copies what the stack wrote below oldComposeDir on the host into projectDir. The stack
// is stopped for that, after build made the new images, so the copy is complete. The caller ends the
// move with done or undo.
func (e *Executor) moveFromTmp(ctx context.Context, image, projectName, projectDir string, build func() error, sendLog sendLogFunc) (m *tmpMove, err error) {
	m = &tmpMove{e: e, projectDir: projectDir}
	if image == "" {
		return m, nil
	}
	if _, err := os.Stat(filepath.Join(projectDir, movedMarker)); err == nil {
		return m, nil
	}
	old := filepath.Join(oldComposeDir, projectName)
	from := mount.Mount{Type: mount.TypeBind, Source: old, Target: "/from", ReadOnly: true}
	code, out, err := e.runHelper(ctx, image, `[ -z "$(find /from ! -type d | head -n 1)" ] || exit 3`, from)
	if err != nil && strings.Contains(err.Error(), "bind source path does not exist") {
		return m, nil
	}
	if err == nil && code != 0 && code != 3 {
		err = fmt.Errorf("exit code %d: %s", code, out)
	}
	if err != nil {
		return m, fmt.Errorf("looking for data of the stack in %s failed: %w", old, err)
	}
	if code == 0 {
		return m, nil
	}

	sendLog("Deploy", fmt.Sprintf("This stack has data in %s on the node, which is emptied when the node restarts. It moves to %s now, and the stack is stopped for that.", old, projectDir), false)
	if err := build(); err != nil {
		return m, err
	}
	if err := m.stop(ctx, projectName); err != nil {
		return m, err
	}
	staging := filepath.Join(projectDir, fromTmpDir)
	if err := os.RemoveAll(staging); err != nil {
		return m, err
	}
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return m, err
	}
	defer os.RemoveAll(staging)
	to := mount.Mount{Type: mount.TypeBind, Source: staging, Target: "/to"}
	code, out, err = e.runHelper(ctx, image, "cp -a /from/. /to/", from, to)
	if err == nil && code != 0 {
		err = fmt.Errorf("exit code %d: %s", code, out)
	}
	if err != nil {
		return m, fmt.Errorf("copying the data of the stack from %s failed: %w", old, err)
	}
	tracked, err := trackedFiles(ctx, filepath.Join(projectDir, "src"))
	if err != nil {
		return m, err
	}
	skipped, err := m.merge(staging, projectDir, tracked)
	if err != nil {
		return m, fmt.Errorf("moving the data of the stack failed: %w", err)
	}
	if len(skipped) > 0 {
		sendLog("Deploy", fmt.Sprintf("Warning: %s are also in the repository, and the ones from the repository are used. The changed ones stay in %s until the node restarts.", strings.Join(skipped, ", "), old), false)
	}
	return m, nil
}

// stop stops the running containers of the stack.
func (m *tmpMove) stop(ctx context.Context, projectName string) error {
	running, err := m.e.dockerCli.ListContainers(ctx, false)
	if err != nil {
		return fmt.Errorf("listing the containers of the node failed: %w", err)
	}
	for _, c := range running {
		if c.Labels["com.docker.compose.project"] != projectName || slices.Contains(m.stopped, c.ID) {
			continue
		}
		m.stopped = append(m.stopped, c.ID)
		if err := m.e.dockerCli.ContainerStop(ctx, c.ID, container.StopOptions{}); err != nil {
			return fmt.Errorf("stopping the stack to move its data failed: %w", err)
		}
	}
	return nil
}

// moveIntoCheckout moves what the stack wrote next to its stored compose file into the checkout.
// Agents up to v0.6.5 resolved the paths of a stored file there (#499).
func (m *tmpMove) moveIntoCheckout(ctx context.Context, projectName string, build func() error, sendLog sendLogFunc) error {
	if m.e.dockerCli == nil {
		return nil
	}
	containers, err := m.e.dockerCli.ListContainers(ctx, true)
	if err != nil {
		return fmt.Errorf("listing the containers of the node failed: %w", err)
	}
	beside := false
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] != projectName {
			continue
		}
		if filepath.Base(c.Labels["com.docker.compose.project.working_dir"]) != projectName {
			return nil // it runs from the checkout, and so does its data
		}
		beside = true
	}
	if !beside {
		return nil
	}
	entries, err := os.ReadDir(m.projectDir)
	if err != nil {
		return err
	}
	entries = slices.DeleteFunc(entries, func(entry fs.DirEntry) bool {
		return slices.Contains(ownFiles, entry.Name()) || !holdsFiles(filepath.Join(m.projectDir, entry.Name()))
	})
	if len(entries) == 0 {
		return nil
	}
	src := filepath.Join(m.projectDir, "src")
	sendLog("Deploy", fmt.Sprintf("The paths of the stored compose file now start in the repository. The data of this stack moves to %s, and the stack is stopped for that.", src), false)
	if err := build(); err != nil {
		return err
	}
	if err := m.stop(ctx, projectName); err != nil {
		return err
	}
	tracked, err := trackedFiles(ctx, src)
	if err != nil {
		return err
	}
	skipped, err := m.swapInto(m.projectDir, src, entries, tracked)
	if err != nil {
		return fmt.Errorf("moving the data of the stack failed: %w", err)
	}
	if len(skipped) > 0 {
		sendLog("Deploy", fmt.Sprintf("Warning: %s are also in the repository, and the ones from the repository are used. The others stay in %s.", strings.Join(skipped, ", "), m.projectDir), false)
	}
	return nil
}

// holdsFiles reports whether path is a file or has one below it. Docker makes empty folders for
// paths that do not exist.
func holdsFiles(path string) bool {
	found := false
	_ = filepath.WalkDir(path, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// swapInto moves entries of from into to, and what was in their place back. Files the repository
// tracks stay as they are, and the entries they win over are returned.
func (m *tmpMove) swapInto(from, to string, entries []fs.DirEntry, tracked map[string]bool) (skipped []string, err error) {
	for _, entry := range entries {
		a, b := filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name())
		inRepository := tracked[b]
		for name := range tracked {
			inRepository = inRepository || strings.HasPrefix(name, b+string(filepath.Separator))
		}
		switch {
		case !inRepository:
			if err = swap(a, b); err == nil {
				m.swapped = append(m.swapped, [2]string{a, b})
			}
		case entry.IsDir() && !tracked[b]:
			var below []fs.DirEntry
			var more []string
			if below, err = os.ReadDir(a); err == nil {
				more, err = m.swapInto(a, b, below, tracked)
			}
			skipped = append(skipped, more...)
		default:
			skipped = append(skipped, entry.Name())
		}
		if err != nil {
			return skipped, err
		}
	}
	return skipped, nil
}

// swap exchanges two paths of one file system. Either may be missing.
func swap(a, b string) error {
	aside := b + ".tako-swap"
	if err := os.Rename(b, aside); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	err := os.Rename(a, b)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		if err = os.Rename(aside, a); err == nil || errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		_ = os.Rename(b, a)
	}
	_ = os.Rename(aside, b)
	return err
}

// merge moves the entries of from into to. Files the repository tracks stay as they are and are
// returned: a deploy puts those back anyway.
func (m *tmpMove) merge(from, to string, tracked map[string]bool) (skipped []string, err error) {
	entries, err := os.ReadDir(from)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		src, dst := filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name())
		info, statErr := os.Lstat(dst)
		switch {
		case errors.Is(statErr, fs.ErrNotExist):
			m.moved = append(m.moved, dst)
			err = os.Rename(src, dst)
		case statErr != nil:
			err = statErr
		case entry.IsDir() && info.IsDir():
			var more []string
			more, err = m.merge(src, dst, tracked)
			skipped = append(skipped, more...)
		case entry.IsDir():
			// Docker made an empty folder on the host where the repository has a file.
		case tracked[dst]:
			skipped = append(skipped, entry.Name())
		default:
			m.moved = append(m.moved, dst)
			err = os.Rename(src, dst)
		}
		if err != nil {
			return skipped, err
		}
	}
	return skipped, nil
}

// done records that the stack runs from its new folder.
func (m *tmpMove) done() error {
	return os.WriteFile(filepath.Join(m.projectDir, movedMarker), nil, 0o600)
}

// undo starts the stack again on its old data. The copy goes, as the stack writes to the old one.
func (m *tmpMove) undo(ctx context.Context, sendLog sendLogFunc) {
	for _, pair := range slices.Backward(m.swapped) {
		if err := swap(pair[0], pair[1]); err != nil {
			sendLog("Deploy", fmt.Sprintf("Moving %s back to %s failed: %v", pair[1], pair[0], err), true)
		}
	}
	for _, path := range m.moved {
		if err := os.RemoveAll(path); err != nil {
			log.Printf("[tako-agent] removing the unused copy %s: %v", path, err)
		}
	}
	for _, id := range m.stopped {
		if err := m.e.dockerCli.ContainerStart(ctx, id, container.StartOptions{}); err != nil {
			sendLog("Deploy", fmt.Sprintf("Starting the stopped container %.12s again failed: %v", id, err), true)
		}
	}
}

// trackedFiles returns the files that git tracks in the checkout dir, or none without a checkout.
func trackedFiles(ctx context.Context, dir string) (map[string]bool, error) {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return nil, nil
	}
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "ls-files", "-z", "--recurse-submodules").Output()
	if err != nil {
		return nil, fmt.Errorf("listing the files of the repository failed: %w", err)
	}
	files := map[string]bool{}
	for _, name := range strings.Split(string(out), "\x00") {
		files[filepath.Join(dir, name)] = true
	}
	return files, nil
}

// runHelper runs a shell script in a short-lived container of the agent's own image, which is always
// on the node, with folders of the host.
func (e *Executor) runHelper(ctx context.Context, image, script string, mounts ...mount.Mount) (code int, output string, err error) {
	created, err := e.dockerCli.ContainerCreate(ctx,
		&container.Config{Image: image, Entrypoint: []string{"sh", "-c", script}},
		&container.HostConfig{Mounts: mounts, NetworkMode: "none"}, nil, nil, fmt.Sprintf("tako-move-%d", time.Now().UnixNano()))
	if err != nil {
		return 0, "", err
	}
	defer func() {
		rmCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if err := e.dockerCli.ContainerRemove(rmCtx, created.ID, container.RemoveOptions{Force: true}); err != nil {
			log.Printf("[tako-agent] removing the helper container %.12s: %v", created.ID, err)
		}
	}()
	if err := e.dockerCli.ContainerStart(ctx, created.ID, container.StartOptions{}); err != nil {
		return 0, "", err
	}
	for {
		info, err := e.dockerCli.ContainerInspect(ctx, created.ID)
		if err != nil {
			return 0, "", err
		}
		if info.ContainerJSONBase != nil && info.State != nil && !info.State.Running && info.State.Status != "created" {
			output, _ = e.dockerCli.ContainerLogs(ctx, created.ID, 5)
			return info.State.ExitCode, strings.TrimSpace(output), nil
		}
		select {
		case <-ctx.Done():
			return 0, "", ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// missingEnvFiles returns the env_file entries of a compose file that must exist and do not.
func missingEnvFiles(content []byte, dir string) []string {
	var file struct {
		Services map[string]struct {
			EnvFile yaml.Node `yaml:"env_file"`
		} `yaml:"services"`
	}
	if yaml.Unmarshal(content, &file) != nil {
		return nil // Compose says what is wrong with it.
	}
	var missing []string
	for _, service := range file.Services {
		entries := []*yaml.Node{&service.EnvFile}
		if service.EnvFile.Kind == yaml.SequenceNode {
			entries = service.EnvFile.Content
		}
		for _, entry := range entries {
			spec := struct {
				Path     string `yaml:"path"`
				Required *bool  `yaml:"required"`
			}{}
			if entry.Kind == yaml.ScalarNode {
				spec.Path = entry.Value
			} else if entry.Decode(&spec) != nil {
				continue
			}
			if spec.Path == "" || strings.Contains(spec.Path, "$") || (spec.Required != nil && !*spec.Required) {
				continue
			}
			path := spec.Path
			if !filepath.IsAbs(path) {
				path = filepath.Join(dir, path)
			}
			if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
				missing = append(missing, filepath.Clean(spec.Path))
			}
		}
	}
	slices.Sort(missing)
	return slices.Compact(missing)
}

// removeComposeProject removes the files of a deleted stack. What the stack itself wrote next to
// them stays, as its volumes do.
func removeComposeProject(projectDir string) error {
	src := filepath.Join(projectDir, "src")
	var errs []error
	for _, name := range []string{"compose.yml", ".env", logLimitsFile, movedMarker, fromTmpDir} {
		errs = append(errs, os.RemoveAll(filepath.Join(projectDir, name)))
	}
	if _, err := os.Stat(src); err == nil {
		own, err := exec.Command("git", "-C", src, "status", "--porcelain", "--ignored").Output()
		if err == nil && len(own) == 0 {
			errs = append(errs, os.RemoveAll(src))
		}
	}
	if left, err := os.ReadDir(projectDir); err == nil && len(left) == 0 {
		errs = append(errs, os.Remove(projectDir))
	} else if err == nil {
		log.Printf("[tako-agent] kept the files that a removed stack wrote in %s", projectDir)
	}
	return errors.Join(errs...)
}

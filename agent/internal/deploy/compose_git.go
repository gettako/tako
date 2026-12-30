package deploy

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// composeFileCandidates are the names looked up in a repository when no compose path is configured,
// in the order of Docker.
var composeFileCandidates = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}

// syncComposeRepo puts the repository at the requested commit into dir and returns its HEAD hash.
// An existing checkout is updated in place so untracked files, such as data directories
// bind-mounted by the stack, survive a redeploy.
func syncComposeRepo(ctx context.Context, repoURL, branch, commitHash, dir string, sendLog func(step, msg string, isError bool)) (string, error) {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", fmt.Errorf("failed to create checkout directory: %w", err)
		}
		return cloneRepo(ctx, repoURL, branch, commitHash, dir, sendLog)
	}

	ref := commitHash
	if ref == "" || ref == "main" || ref == "master" {
		ref = branch
	}
	if ref == "" {
		ref = "HEAD"
	}
	sendLog("Clone", fmt.Sprintf("Updating checkout of %s to %s...", redactCredentials(repoURL, repoURL), ref), false)
	for _, args := range [][]string{
		{"-C", dir, "remote", "set-url", "origin", repoURL},
		{"-C", dir, "fetch", "--depth", "1", "origin", ref},
		{"-C", dir, "checkout", "-f", "FETCH_HEAD"},
	} {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.WaitDelay = commandWaitDelay
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			msg := redactCredentials(strings.TrimSpace(string(out)), repoURL)
			sendLog("Clone", fmt.Sprintf("Git update failed: %s (%v)", msg, err), true)
			return "", fmt.Errorf("git update failed: %s (%w)", msg, err)
		}
	}
	if err := updateSubmodules(ctx, repoURL, dir, sendLog); err != nil {
		return "", err
	}
	return logHeadCommit(ctx, dir, sendLog), nil
}

// findComposeFile returns the compose file inside the checkout in dir. An empty path selects the
// first conventional name that exists; a configured path must stay inside the checkout.
func findComposeFile(dir, path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		for _, name := range composeFileCandidates {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				return filepath.Join(dir, name), nil
			}
		}
		return "", fmt.Errorf("no compose file found in the repository (looked for %s)", strings.Join(composeFileCandidates, ", "))
	}
	cleaned := filepath.Clean(path)
	if filepath.IsAbs(cleaned) || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("compose file path %q must be relative to the repository root", path)
	}
	full := filepath.Join(dir, cleaned)
	if _, err := os.Stat(full); err != nil {
		return "", fmt.Errorf("compose file %q not found in the repository", path)
	}
	return full, nil
}

// composeServiceNames returns the services a compose file declares, or none if it cannot be read.
func composeServiceNames(content []byte) map[string]bool {
	var file struct {
		Services map[string]any `yaml:"services"`
	}
	if yaml.Unmarshal(content, &file) != nil {
		return nil
	}
	names := make(map[string]bool, len(file.Services))
	for name := range file.Services {
		names[name] = true
	}
	return names
}

// missingServices lists the services in a that are not in b, by name.
func missingServices(a, b map[string]bool) []string {
	var out []string
	for name := range a {
		if !b[name] {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// checkDetectedCompose refuses a compose file that was only found by its conventional name when it
// is a different stack than the one stored for the service: one repository can hold several. A
// stack that changed over time keeps some of its services and passes.
func checkDetectedCompose(srcDir, detected string, content []byte, stored string) error {
	want, got := composeServiceNames([]byte(stored)), composeServiceNames(content)
	missing := missingServices(want, got)
	if len(missing) == 0 || len(got) == 0 {
		return nil
	}
	better, fewest := "", len(missing)
	files, _ := filepath.Glob(filepath.Join(srcDir, "*compose*.y*ml"))
	for _, file := range files {
		other, err := os.ReadFile(file)
		if err != nil || file == detected {
			continue
		}
		if n := len(missingServices(want, composeServiceNames(other))); n < fewest {
			better, fewest = filepath.Base(file), n
		}
	}
	if better == "" && len(missing) < len(want) {
		return nil
	}
	hint := "Set the compose file path in the service settings"
	if better != "" {
		hint += fmt.Sprintf(", %s matches the stored one", better)
	}
	return fmt.Errorf("%s in the repository is a different stack than the one stored for this service, so nothing was deployed. It has no %s. %s",
		filepath.Base(detected), strings.Join(missing, ", "), hint)
}

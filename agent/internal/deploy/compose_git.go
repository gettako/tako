package deploy

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// composeFileCandidates are the names looked up in a repository when no compose path is configured.
var composeFileCandidates = []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"}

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
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			msg := redactCredentials(strings.TrimSpace(string(out)), repoURL)
			sendLog("Clone", fmt.Sprintf("Git update failed: %s (%v)", msg, err), true)
			return "", fmt.Errorf("git update failed: %s (%w)", msg, err)
		}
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

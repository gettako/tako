// Package deploy manages container deployment execution, Git repository builds,
// host port management, Traefik routing configuration, and deployment retention.
package deploy

import (
	"archive/tar"
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gettako.dev/tako/agent/internal/docker"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/registry"
)

// redactCredentials hides the password embedded in repoURL (a GitHub installation token)
// wherever it appears in s, so it never reaches deployment logs.
func redactCredentials(s, repoURL string) string {
	u, err := url.Parse(repoURL)
	if err != nil || u.User == nil {
		return s
	}
	if pw, ok := u.User.Password(); ok && pw != "" {
		return strings.ReplaceAll(s, pw, "***")
	}
	return s
}

// normalizeRepoURL expands shorthand repository references (e.g. "owner/repo",
// "github.com/owner/repo", "gitlab.com/group/repo") into cloneable HTTPS URLs
// while leaving full URLs (https/http/ssh/git@) and local filesystem paths intact.
func normalizeRepoURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "ssh://") ||
		strings.HasPrefix(lower, "git://") ||
		strings.HasPrefix(lower, "file://") {
		return s
	}
	// SCP-like SSH syntax (e.g. git@github.com:owner/repo.git)
	if colonIdx := strings.Index(s, ":"); colonIdx > 0 {
		atIdx := strings.Index(s, "@")
		slashIdx := strings.Index(s, "/")
		if atIdx >= 0 && atIdx < colonIdx && (slashIdx == -1 || colonIdx < slashIdx) {
			return s
		}
	}
	// Local filesystem paths remain untouched
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") || strings.HasPrefix(s, "~") {
		return s
	}

	s = strings.TrimRight(s, "/")
	parts := strings.Split(s, "/")

	// Host-prefixed shorthand: github.com/owner/repo, gitlab.com/org/sub/repo, etc.
	if len(parts) >= 3 && strings.Contains(parts[0], ".") {
		if !strings.HasSuffix(strings.ToLower(s), ".git") {
			s += ".git"
		}
		return "https://" + s
	}

	// Bare GitHub shorthand: owner/repo
	if len(parts) == 2 && parts[0] != "" && parts[1] != "" && !strings.Contains(parts[0], ".") {
		if !strings.HasSuffix(strings.ToLower(s), ".git") {
			s += ".git"
		}
		return "https://github.com/" + s
	}

	return s
}

const buildInputsLabel = "tako.build.inputs"

// buildInputs identifies what an image is built from.
func buildInputs(req *takov1.DeployRequest, commit string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{normalizeRepoURL(req.GetRepository()), commit, strings.TrimSpace(req.GetDockerfile())}, "\x00")))
	return hex.EncodeToString(sum[:])
}

// handleGitBuild clones the Git repository, resolves commits, and builds or caches the Docker image.
func (e *Executor) handleGitBuild(
	ctx context.Context,
	req *takov1.DeployRequest,
	targetImage string,
	sendLog func(step, msg string, isError bool),
) (string, error) {
	commitHash := req.GetCommitHash()

	// Reuse the image on this node when it was built from the same commit with the same Dockerfile setting.
	if e.dockerCli != nil && commitHash != "" && commitHash != "main" && commitHash != "master" {
		img, _, err := e.dockerCli.ImageInspectWithRaw(ctx, targetImage)
		if err == nil && img.Config != nil && img.Config.Labels[buildInputsLabel] == buildInputs(req, commitHash) {
			sendLog("Build", fmt.Sprintf("Using cached local image %s for commit %s", targetImage, commitHash), false)
			return commitHash, nil
		}
	}

	repoURL := normalizeRepoURL(req.GetRepository())
	branch := req.GetBranch()
	rawDockerfile := strings.TrimSpace(req.GetDockerfile())
	var dockerfileName string
	var customDockerfileContent string

	if strings.Contains(rawDockerfile, "\n") || strings.HasPrefix(strings.ToUpper(rawDockerfile), "FROM ") {
		dockerfileName = "Dockerfile"
		customDockerfileContent = rawDockerfile
	} else if rawDockerfile != "" {
		cleaned := filepath.Clean(rawDockerfile)
		if strings.HasPrefix(cleaned, "..") || filepath.IsAbs(cleaned) {
			dockerfileName = "Dockerfile"
		} else {
			dockerfileName = cleaned
		}
	} else {
		dockerfileName = "Dockerfile"
	}

	tmpDir, err := os.MkdirTemp("", "tako-repo-*")
	if err != nil {
		sendLog("Clone", fmt.Sprintf("Failed to create build temporary directory: %v", err), true)
		return "", fmt.Errorf("temp dir error: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	actualHash, err := cloneRepo(ctx, repoURL, branch, commitHash, tmpDir, sendLog)
	if err != nil {
		return "", err
	}

	dockerfilePath := filepath.Join(tmpDir, dockerfileName)
	if _, err := os.Stat(dockerfilePath); os.IsNotExist(err) {
		if customDockerfileContent != "" {
			_ = os.WriteFile(dockerfilePath, []byte(customDockerfileContent), 0o644)
		} else {
			content, notice := generatedDockerfile(tmpDir)
			sendLog("Build", "Notice: "+dockerfileName+" not found, "+notice, false)
			_ = os.WriteFile(dockerfilePath, []byte(content), 0o644)
		}
	}

	sendLog("Build", fmt.Sprintf("Building Dockerfile %s with context %s...", dockerfileName, tmpDir), false)

	if e.dockerCli != nil {
		tarStream, err := createTarArchive(tmpDir)
		if err != nil {
			sendLog("Build", fmt.Sprintf("Failed to archive build context: %v", err), true)
			return actualHash, fmt.Errorf("archive build context error: %w", err)
		}

		buildTags := []string{
			targetImage,
			fmt.Sprintf("tako/%s:latest", req.GetServiceName()),
		}
		if actualHash != "" && len(actualHash) >= 8 {
			buildTags = append(buildTags, fmt.Sprintf("tako/%s:%s", req.GetServiceName(), actualHash[:8]))
		}

		buildOpts := types.ImageBuildOptions{
			Tags:       buildTags,
			Dockerfile: dockerfileName,
			Remove:     true,
			Labels:     map[string]string{buildInputsLabel: buildInputs(req, actualHash)},
		}

		if auth := req.GetEnvVars()["_TAKO_REGISTRY_AUTH"]; auth != "" {
			if decoded, err := base64.StdEncoding.DecodeString(auth); err == nil {
				var ac registry.AuthConfig
				if err := json.Unmarshal(decoded, &ac); err == nil {
					serverAddr := ac.ServerAddress
					if serverAddr == "" {
						serverAddr = "https://index.docker.io/v1/"
					}
					buildOpts.AuthConfigs = map[string]registry.AuthConfig{
						serverAddr: ac,
					}
					if strings.Contains(serverAddr, "docker.io") {
						buildOpts.AuthConfigs["docker.io"] = ac
						buildOpts.AuthConfigs["https://index.docker.io/v1/"] = ac
						buildOpts.AuthConfigs["registry-1.docker.io"] = ac
					}
					sendLog("Build", "Configured private registry authentication for image build", false)
				}
			}
		}

		resp, err := e.dockerCli.ImageBuild(ctx, tarStream, buildOpts)
		if err != nil {
			sendLog("Build", fmt.Sprintf("Docker ImageBuild failed: %v", err), true)
			return actualHash, fmt.Errorf("docker image build error: %w", err)
		}
		defer resp.Body.Close()
		scanner := bufio.NewScanner(resp.Body)
		var buildErr error
		for scanner.Scan() {
			line := scanner.Text()
			var msg struct {
				Stream string `json:"stream"`
				Error  string `json:"error"`
			}
			if jsonErr := json.Unmarshal([]byte(line), &msg); jsonErr == nil {
				if msg.Error != "" {
					sendLog("Build", msg.Error, true)
					buildErr = fmt.Errorf("docker build error: %s", msg.Error)
				} else if s := strings.TrimSpace(msg.Stream); s != "" {
					sendLog("Build", s, false)
				}
			} else if strings.TrimSpace(line) != "" {
				sendLog("Build", line, false)
			}
		}
		if buildErr != nil {
			return actualHash, buildErr
		}
	}

	sendLog("Build", fmt.Sprintf("Successfully tagged %s", targetImage), false)
	return actualHash, nil
}

// cloneRepo shallow-clones repoURL into dir, checks out commitHash when one is given and logs
// the resulting HEAD commit. It returns the full hash of HEAD.
func cloneRepo(ctx context.Context, repoURL, branch, commitHash, dir string, sendLog func(step, msg string, isError bool)) (string, error) {
	sendLog("Clone", fmt.Sprintf("Cloning repository %s (branch: %s)...", redactCredentials(repoURL, repoURL), branch), false)

	cloneArgs := []string{"clone", "--depth", "1"}
	if branch != "" {
		cloneArgs = append(cloneArgs, "--branch", branch)
	}
	cloneArgs = append(cloneArgs, "--", repoURL, dir)

	cmd := exec.CommandContext(ctx, "git", cloneArgs...)
	cmd.WaitDelay = commandWaitDelay
	// Prevent Git from hanging indefinitely on credential prompt if network or auth fails
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		outStr := redactCredentials(strings.TrimSpace(string(out)), repoURL)
		sendLog("Clone", fmt.Sprintf("Git clone failed: %s (%v)", outStr, err), true)
		return "", fmt.Errorf("git clone failed: %s (%w)", outStr, err)
	}

	sendLog("Clone", fmt.Sprintf("Successfully cloned %s", redactCredentials(repoURL, repoURL)), false)

	// main and master stand for "no commit chosen", as in the rest of the deploy.
	if commitHash != "" && commitHash != "main" && commitHash != "master" {
		if err := checkoutCommit(ctx, dir, commitHash); err != nil {
			msg := redactCredentials(err.Error(), repoURL)
			sendLog("Clone", fmt.Sprintf("Error: commit %s cannot be checked out: %s", commitHash, msg), true)
			return "", fmt.Errorf("commit %s cannot be checked out: %s", commitHash, msg)
		}
	}

	if err := updateSubmodules(ctx, repoURL, dir, sendLog); err != nil {
		return "", err
	}
	return logHeadCommit(ctx, dir, sendLog), nil
}

// updateSubmodules fetches the submodules of the checkout in dir, nested ones included, at the
// commits the repository names. A submodule with "update = none" in .gitmodules is skipped by git.
func updateSubmodules(ctx context.Context, repoURL, dir string, sendLog func(step, msg string, isError bool)) error {
	if _, err := os.Stat(filepath.Join(dir, ".gitmodules")); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	sendLog("Clone", "Fetching submodules...", false)
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	env = append(env, submoduleConfig(repoURL)...)
	for _, args := range [][]string{
		{"-C", dir, "submodule", "sync", "--quiet", "--recursive"},
		{"-C", dir, "submodule", "update", "--quiet", "--init", "--recursive", "--force", "--depth", "1"},
	} {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.WaitDelay = commandWaitDelay
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			err = fmt.Errorf("a submodule cannot be fetched: %s (%w). For a private submodule on GitHub, give the GitHub App of Tako access to it. It must have the same owner as this repository",
				strings.ReplaceAll(redactCredentials(strings.TrimSpace(string(out)), repoURL), dir+"/", ""), err)
			sendLog("Clone", "Error: "+err.Error(), true)
			return err
		}
	}
	return nil
}

// submoduleConfig is the git configuration, as environment variables, that lets submodules on the
// host of repoURL be fetched over HTTP like the repository itself: SSH addresses are rewritten, as
// the agent has no SSH key, and the token goes along to repositories of the same owner only.
func submoduleConfig(repoURL string) []string {
	u, err := url.Parse(repoURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil
	}
	owner, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
	plain := url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/"}
	withToken := url.URL{Scheme: u.Scheme, Host: u.Host, User: u.User, Path: "/" + owner + "/"}
	var env []string
	rewrite := func(to, from string) {
		n := len(env) / 2
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=url.%s.insteadOf", n, to), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n, from))
	}
	for _, from := range []string{"git@" + u.Hostname() + ":", "ssh://git@" + u.Hostname() + "/"} {
		rewrite(plain.String(), from)
		if u.User != nil {
			rewrite(withToken.String(), from+owner+"/")
		}
	}
	if u.User != nil {
		rewrite(withToken.String(), plain.String()+owner+"/")
	}
	return append(env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(env)/2))
}

// checkoutCommit checks out commit in a shallow clone, fetching it first when it is missing.
func checkoutCommit(ctx context.Context, dir, commit string) error {
	git := func(args ...string) error {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
		cmd.WaitDelay = commandWaitDelay
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%s (%w)", strings.TrimSpace(string(out)), err)
		}
		return nil
	}
	if git("checkout", "--detach", commit) == nil {
		return nil
	}
	if git("fetch", "--depth", "1", "origin", commit) == nil {
		return git("checkout", "--detach", "FETCH_HEAD")
	}
	// A server may refuse to send a commit by its hash, and never knows an abbreviated one.
	if err := git("fetch", "--unshallow"); err != nil {
		return err
	}
	return git("checkout", "--detach", commit)
}

// logHeadCommit reports the HEAD commit of the checkout in dir in the "HEAD commit" form the
// server parses to record the commit on the deployment, and returns its hash.
func logHeadCommit(ctx context.Context, dir string, sendLog func(step, msg string, isError bool)) string {
	headCommitCmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "HEAD")
	headCommitCmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	headCommitOut, _ := headCommitCmd.Output()
	actualHash := strings.TrimSpace(string(headCommitOut))

	msgCmd := exec.CommandContext(ctx, "git", "-C", dir, "log", "-1", "--format=%s")
	msgCmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	msgOut, _ := msgCmd.Output()
	actualMsg := strings.TrimSpace(string(msgOut))

	authorCmd := exec.CommandContext(ctx, "git", "-C", dir, "log", "-1", "--format=%an")
	authorCmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	authorOut, _ := authorCmd.Output()
	actualAuthor := strings.TrimSpace(string(authorOut))

	if actualHash != "" {
		sendLog("Clone", fmt.Sprintf("HEAD commit %s: %s (by %s)", actualHash, actualMsg, actualAuthor), false)
	}

	return actualHash
}

// createTarArchive packs the files in srcDir into an in-memory tar stream
// suitable for sending to Docker's ImageBuild API, excluding any .git directory.
func createTarArchive(srcDir string) (io.Reader, error) {
	pr, pw := io.Pipe()

	go func() {
		tw := tar.NewWriter(pw)
		err := filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.Name() == ".git" {
				if info.IsDir() {
					return filepath.SkipDir
				}
				return nil // a submodule has a file that points to the .git directory
			}
			relPath, err := filepath.Rel(srcDir, path)
			if err != nil {
				return err
			}
			if relPath == "." {
				return nil
			}
			header, err := tar.FileInfoHeader(info, info.Name())
			if err != nil {
				return err
			}
			header.Name = filepath.ToSlash(relPath)
			if err := tw.WriteHeader(header); err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return nil
			}
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			defer file.Close()
			_, err = io.Copy(tw, file)
			return err
		})
		if err != nil {
			_ = tw.Close()
			_ = pw.CloseWithError(err)
			return
		}
		if err := tw.Close(); err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		_ = pw.Close()
	}()

	return pr, nil
}

// generatedDockerfile is what a repository without a Dockerfile is built with.
func generatedDockerfile(dir string) (content, notice string) {
	has := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}
	switch {
	case has("package.json"):
		return "FROM " + docker.NodeImage + "\nWORKDIR /app\nCOPY package*.json ./\nRUN npm install --production\nCOPY . .\nEXPOSE 3000\nCMD [\"npm\", \"start\"]\n",
			"auto-generated standard Node.js Dockerfile"
	case has("go.mod"):
		return "FROM " + docker.GolangImage + " AS builder\nWORKDIR /app\nCOPY go.mod go.sum* ./\nRUN go mod download || true\nCOPY . .\nRUN CGO_ENABLED=0 go build -o /app/server .\nFROM " + docker.AlpineImage + "\nWORKDIR /app\nCOPY --from=builder /app/server /app/server\nEXPOSE 8080\nCMD [\"/app/server\"]\n",
			"auto-generated standard Go Dockerfile"
	default:
		return "FROM " + docker.AlpineImage + "\nCMD [\"echo\", \"tako app running\"]\n",
			"creating minimal fallback Dockerfile"
	}
}

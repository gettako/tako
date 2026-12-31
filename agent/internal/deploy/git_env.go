package deploy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

type gitSSHKey struct{}

// withDeployKey lets git reach a repository over SSH with the key of the service, for as long as
// the context is used. done removes the key from the disk.
func withDeployKey(ctx context.Context, key string) (_ context.Context, done func(), err error) {
	if key == "" {
		return ctx, func() {}, nil
	}
	dir, err := os.MkdirTemp("", "tako-key-*") // only the agent can open it
	if err != nil {
		return ctx, nil, err
	}
	done = func() { _ = os.RemoveAll(dir) }
	file := filepath.Join(dir, "id")
	if err := os.WriteFile(file, []byte(key), 0o600); err != nil {
		done()
		return ctx, nil, err
	}
	// The first connection to a host keeps its key, and a host that has another one later is refused.
	hosts := filepath.Join(filepath.Dir(os.Getenv("TAKO_STATE_FILE")), "known_hosts")
	if os.Getenv("TAKO_STATE_FILE") == "" {
		hosts = "/data/known_hosts"
	}
	command := strings.Join([]string{"ssh", "-F", "none", "-i", shellQuote(file), "-o", "IdentitiesOnly=yes", "-o", "BatchMode=yes",
		"-o", "ConnectTimeout=20", "-o", "StrictHostKeyChecking=accept-new", "-o", shellQuote("UserKnownHostsFile=" + hosts)}, " ")
	return context.WithValue(ctx, gitSSHKey{}, command), done, nil
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// gitEnv is the environment of every git command: it never asks for a password, and uses the
// deploy key of the context.
func gitEnv(ctx context.Context) []string {
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if command, ok := ctx.Value(gitSSHKey{}).(string); ok {
		env = append(env, "GIT_SSH_COMMAND="+command)
	}
	return env
}

package docker

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
)

// prompt is "user@host folder #" in color, in the escapes that bash and the sh of BusyBox share.
const prompt = `\[\e[1;32m\]\u\[\e[0m\]@\[\e[1;36m\]\h \[\e[1;33m\]\w\[\e[0m\] \$ `

// loginShell prefers bash, for its completion and history, and takes sh where there is none. The
// first line it prints is its PID in the container, which exec keeps. The startup files of bash
// often set a plain prompt, so ours is set once after them. Other shells print the escapes as they
// are and keep their own prompt.
const loginShell = `echo $$
export TAKO_PS1='` + prompt + `'
if command -v bash >/dev/null 2>&1; then
  export PROMPT_COMMAND='PS1=$TAKO_PS1; unset PROMPT_COMMAND TAKO_PS1'
  exec bash
fi
[ -z "$BB_ASH_VERSION" ] || export PS1="$TAKO_PS1"
unset TAKO_PS1
exec sh`

// Terminal is a shell running on a PTY inside a container.
type Terminal struct {
	c         *Client
	container string
	id        string
	pid       int
	conn      types.HijackedResponse
}

// OpenTerminal starts an interactive shell in a container.
func (c *Client) OpenTerminal(ctx context.Context, containerName string, cols, rows uint) (*Terminal, error) {
	if c.cli == nil {
		return nil, errors.New("docker client not available")
	}
	target, err := c.resolveTarget(ctx, containerName)
	if err != nil {
		return nil, err
	}
	size := &[2]uint{rows, cols}
	if cols == 0 || rows == 0 {
		size = nil
	}
	created, err := c.cli.ContainerExecCreate(ctx, target, container.ExecOptions{
		Tty: true, AttachStdin: true, AttachStdout: true, AttachStderr: true,
		ConsoleSize: size,
		Env:         []string{"TERM=xterm-256color"},
		Cmd:         []string{"/bin/sh", "-c", loginShell},
	})
	if err != nil {
		return nil, fmt.Errorf("could not start a shell: %w", err)
	}
	conn, err := c.cli.ContainerExecAttach(ctx, created.ID, container.ExecStartOptions{Tty: true, ConsoleSize: size})
	if err != nil {
		return nil, fmt.Errorf("could not start a shell: %w", err)
	}
	_ = conn.Conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	line, err := conn.Reader.ReadString('\n')
	_ = conn.Conn.SetReadDeadline(time.Time{})
	line = strings.TrimSpace(line)
	pid, convErr := strconv.Atoi(line)
	if err != nil || convErr != nil {
		conn.Close()
		if line == "" {
			line = errString(err)
		}
		// Docker reports a missing /bin/sh here rather than as an error above.
		if _, err := c.cli.ContainerStatPath(ctx, target, "/bin/sh"); client.IsErrNotFound(err) {
			return nil, errors.New("this image has no shell, so the terminal is not available")
		}
		return nil, fmt.Errorf("could not start a shell: %s", line)
	}
	return &Terminal{c: c, container: target, id: created.ID, pid: pid, conn: conn}, nil
}

// Read returns what the shell prints. It fails once the shell has ended.
func (t *Terminal) Read(p []byte) (int, error) { return t.conn.Reader.Read(p) }

// Write sends keystrokes.
func (t *Terminal) Write(p []byte) (int, error) { return t.conn.Conn.Write(p) }

// Resize tells the PTY how large the window is.
func (t *Terminal) Resize(ctx context.Context, cols, rows uint) error {
	return t.c.cli.ContainerExecResize(ctx, t.id, container.ResizeOptions{Width: cols, Height: rows})
}

// ExitCode returns the shell's exit code after Read has reported its end.
func (t *Terminal) ExitCode(ctx context.Context) (int, error) {
	res, err := t.c.cli.ContainerExecInspect(ctx, t.id)
	if err != nil {
		return 0, err
	}
	if res.Running {
		return 0, errors.New("the connection to the shell was lost")
	}
	return res.ExitCode, nil
}

// Close ends the shell and what runs in its foreground. Closing the connection alone leaves both
// running in the container.
func (t *Terminal) Close() {
	t.conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if res, err := t.c.cli.ContainerExecInspect(ctx, t.id); err != nil || !res.Running {
		return
	}
	if _, code, err := t.c.Exec(ctx, t.container, fmt.Sprintf("kill -HUP %d", t.pid)); err != nil || code != 0 {
		log.Printf("[tako-agent] could not end the shell %d in %s: exit %d, %v", t.pid, t.container, code, err)
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

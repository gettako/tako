package daemon

import (
	"context"
	"log"
	"sync"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// maxUnackedOutput is how much output may be on its way to the viewer before the shell has to wait.
const maxUnackedOutput = 256 << 10

// shell is a docker.Terminal, or a fake one in tests.
type shell interface {
	Read(p []byte) (int, error)
	Write(p []byte) (int, error)
	Resize(ctx context.Context, cols, rows uint) error
	ExitCode(ctx context.Context) (int, error)
	Close()
}

func (d *Daemon) openShell(ctx context.Context, containerID string, cols, rows uint) (shell, error) {
	if d.dockerCli == nil {
		return nil, terminalError("docker is not available on this node")
	}
	t, err := d.dockerCli.OpenTerminal(ctx, containerID, cols, rows)
	if err != nil {
		return nil, err
	}
	return t, nil
}

type openShell func(ctx context.Context, containerID string, cols, rows uint) (shell, error)

// terminals are the interactive shells opened over one task stream. They end with the stream.
type terminals struct {
	ctx  context.Context
	open openShell
	send func(taskID string, out *takov1.TerminalOutput) error

	mu       sync.Mutex
	sessions map[string]*terminalSession
}

type terminalSession struct {
	input  chan *takov1.TerminalInput
	cancel context.CancelCauseFunc

	mu      sync.Mutex
	changed *sync.Cond
	unacked int
	done    bool
}

type terminalError string

func (e terminalError) Error() string { return string(e) }

func newTerminals(ctx context.Context, open openShell, send func(string, *takov1.TerminalOutput) error) *terminals {
	return &terminals{ctx: ctx, open: open, send: send, sessions: map[string]*terminalSession{}}
}

// handle takes the next message of a session. It is called from the stream's receive loop, because
// keystrokes must stay in order, so it never blocks.
func (t *terminals) handle(taskID string, in *takov1.TerminalInput) {
	t.mu.Lock()
	s := t.sessions[taskID]
	if s == nil {
		if in.GetContainerId() != "" {
			ctx, cancel := context.WithCancelCause(t.ctx)
			s = &terminalSession{input: make(chan *takov1.TerminalInput, 256), cancel: cancel}
			s.changed = sync.NewCond(&s.mu)
			t.sessions[taskID] = s
			go t.run(ctx, taskID, s, in)
		}
		t.mu.Unlock()
		return // else a late message for a shell that has ended
	}
	t.mu.Unlock()

	if in.GetClose() {
		s.cancel(nil)
		return
	}
	if ack := in.GetAck(); ack > 0 {
		s.mu.Lock()
		s.unacked -= int(ack)
		s.mu.Unlock()
		s.changed.Broadcast()
	}
	if len(in.GetData()) == 0 && in.GetCols() == 0 {
		return
	}
	select {
	case s.input <- in:
	default:
		s.cancel(terminalError("the program does not read its input"))
	}
}

func (t *terminals) run(ctx context.Context, taskID string, s *terminalSession, first *takov1.TerminalInput) {
	end := &takov1.TerminalOutput{Closed: true}
	defer func() {
		if cause, ok := context.Cause(ctx).(terminalError); ok {
			end.Error = cause.Error()
		}
		s.cancel(nil)
		t.mu.Lock()
		delete(t.sessions, taskID)
		t.mu.Unlock()
		_ = t.send(taskID, end)
	}()

	sh, err := t.open(ctx, first.GetContainerId(), uint(first.GetCols()), uint(first.GetRows()))
	if err != nil {
		end.Error = err.Error()
		return
	}
	context.AfterFunc(ctx, func() {
		s.mu.Lock()
		s.done = true
		s.mu.Unlock()
		s.changed.Broadcast()
		sh.Close() // also ends a Read or Write that is waiting
	})
	if t.send(taskID, &takov1.TerminalOutput{Ready: true}) != nil {
		return
	}

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case in := <-s.input:
				if in.GetCols() > 0 && in.GetRows() > 0 {
					if err := sh.Resize(ctx, uint(in.GetCols()), uint(in.GetRows())); err != nil && ctx.Err() == nil {
						log.Printf("[tako-agent] terminal resize: %v", err)
					}
				}
				if len(in.GetData()) > 0 {
					if _, err := sh.Write(in.GetData()); err != nil {
						return // the reader sees the end too
					}
				}
			}
		}
	}()

	buf := make([]byte, 16<<10)
	for {
		s.mu.Lock()
		for s.unacked >= maxUnackedOutput && !s.done {
			s.changed.Wait()
		}
		s.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
		n, err := sh.Read(buf)
		if n > 0 {
			s.mu.Lock()
			s.unacked += n
			s.mu.Unlock()
			if t.send(taskID, &takov1.TerminalOutput{Data: append([]byte(nil), buf[:n]...)}) != nil {
				return
			}
		}
		if err != nil {
			break
		}
	}
	if ctx.Err() != nil {
		return
	}
	exitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	code, err := sh.ExitCode(exitCtx)
	end.ExitCode = int32(code)
	if err != nil {
		end.Error = "the shell ended: " + err.Error()
	}
}

package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// terminalReadyTimeout is how long a shell may take to start. An agent from before terminals
// ignores the request, so it runs into this too.
var terminalReadyTimeout = 15 * time.Second

// maxTerminalBuffer is far above what an agent sends without an ack.
const maxTerminalBuffer = 4 << 20

// Terminal is one interactive shell in a container, reached through the node's agent.
type Terminal struct {
	sess   *AgentSession
	taskID string

	mu     sync.Mutex
	ready  bool
	buf    []byte
	end    *takov1.TerminalOutput
	signal chan struct{} // holds one token when there is something new
}

// OpenTerminal starts a shell in a container and returns once it runs.
func (o *Orchestrator) OpenTerminal(ctx context.Context, nodeID, containerID string, cols, rows uint32) (*Terminal, error) {
	sess := o.agents.Get(nodeID)
	if sess == nil {
		return nil, errors.New("the node is offline")
	}
	t := &Terminal{sess: sess, taskID: "term-" + randomHex(8), signal: make(chan struct{}, 1)}
	sess.mu.Lock()
	sess.terminals[t.taskID] = t
	sess.mu.Unlock()

	if err := t.send(ctx, &takov1.TerminalInput{ContainerId: containerID, Cols: cols, Rows: rows}); err != nil {
		t.Close()
		return nil, err
	}
	timeout := time.NewTimer(terminalReadyTimeout)
	defer timeout.Stop()
	for {
		t.mu.Lock()
		ready, end := t.ready, t.end
		t.mu.Unlock()
		if ready {
			return t, nil
		}
		if end != nil {
			t.Close()
			return nil, errors.New(end.GetError())
		}
		select {
		case <-t.signal:
		case <-timeout.C:
			t.Close()
			return nil, errors.New("the node did not answer. Its agent may be too old for this terminal, update the node")
		case <-sess.gone:
			t.Close()
			return nil, errors.New("the node went offline")
		case <-ctx.Done():
			t.Close()
			return nil, ctx.Err()
		}
	}
}

// receive runs on the node's receive loop, which every task shares, so it must not block.
func (t *Terminal) receive(out *takov1.TerminalOutput) {
	t.mu.Lock()
	t.ready = t.ready || out.GetReady()
	if t.end == nil {
		t.buf = append(t.buf, out.GetData()...)
		if out.GetClosed() {
			t.end = out
		} else if len(t.buf) > maxTerminalBuffer {
			t.end = &takov1.TerminalOutput{Closed: true, Error: "the agent sent more than it may"}
		}
	}
	t.mu.Unlock()
	select {
	case t.signal <- struct{}{}:
	default:
	}
}

// Read waits for output. It returns io.EOF when the shell has ended; Exit then says how.
func (t *Terminal) Read(ctx context.Context) ([]byte, error) {
	for {
		t.mu.Lock()
		data, end := t.buf, t.end
		t.buf = nil
		t.mu.Unlock()
		if len(data) > 0 {
			return data, nil
		}
		if end != nil {
			return nil, io.EOF
		}
		select {
		case <-t.signal:
		case <-t.sess.gone:
			return nil, errors.New("the node went offline")
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Exit returns how the shell ended, once Read has returned io.EOF.
func (t *Terminal) Exit() (code int, problem string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return int(t.end.GetExitCode()), t.end.GetError()
}

// Ack tells the agent that the viewer has shown n bytes from Read, so it may send as many again.
func (t *Terminal) Ack(ctx context.Context, n uint32) error {
	return t.send(ctx, &takov1.TerminalInput{Ack: n})
}

// Write sends keystrokes to the shell.
func (t *Terminal) Write(ctx context.Context, data []byte) error {
	return t.send(ctx, &takov1.TerminalInput{Data: data})
}

// Resize tells the shell the size of the viewer's window.
func (t *Terminal) Resize(ctx context.Context, cols, rows uint32) error {
	return t.send(ctx, &takov1.TerminalInput{Cols: cols, Rows: rows})
}

// Close ends the shell if it still runs.
func (t *Terminal) Close() {
	t.sess.mu.Lock()
	delete(t.sess.terminals, t.taskID)
	t.sess.mu.Unlock()
	t.mu.Lock()
	ended := t.end != nil
	t.mu.Unlock()
	if ended {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = t.send(ctx, &takov1.TerminalInput{Close: true})
}

func (t *Terminal) send(ctx context.Context, in *takov1.TerminalInput) error {
	select {
	case t.sess.TaskChan <- &takov1.MasterTask{TaskId: t.taskID, NodeId: t.sess.NodeID, Task: &takov1.MasterTask_Terminal{Terminal: in}}:
		return nil
	case <-t.sess.gone:
		return fmt.Errorf("the node went offline")
	case <-ctx.Done():
		return ctx.Err()
	}
}

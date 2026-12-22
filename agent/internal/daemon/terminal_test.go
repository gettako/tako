package daemon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

type fakeShell struct {
	out     *io.PipeReader
	print   *io.PipeWriter
	mu      sync.Mutex
	typed   bytes.Buffer
	sizes   []string
	closed  bool
	blockIn chan struct{} // when set, Write waits for it
}

func newFakeShell() *fakeShell {
	r, w := io.Pipe()
	return &fakeShell{out: r, print: w}
}
func (f *fakeShell) Read(p []byte) (int, error) { return f.out.Read(p) }
func (f *fakeShell) Write(p []byte) (int, error) {
	if f.blockIn != nil {
		<-f.blockIn
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.typed.Write(p)
}
func (f *fakeShell) Resize(_ context.Context, cols, rows uint) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sizes = append(f.sizes, fmt.Sprintf("%dx%d", cols, rows))
	return nil
}
func (f *fakeShell) ExitCode(context.Context) (int, error) { return 3, nil }
func (f *fakeShell) Close() {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	_ = f.out.Close()
}
func (f *fakeShell) isClosed() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.closed }

func startTerminal(t *testing.T, sh *fakeShell, openErr error) (*terminals, chan *takov1.TerminalOutput, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	sent := make(chan *takov1.TerminalOutput, 4096)
	terms := newTerminals(ctx, func(_ context.Context, id string, cols, rows uint) (shell, error) {
		if openErr != nil {
			return nil, openErr
		}
		return sh, sh.Resize(ctx, cols, rows)
	}, func(_ string, out *takov1.TerminalOutput) error { sent <- out; return nil })
	terms.handle("t1", &takov1.TerminalInput{ContainerId: "web", Cols: 80, Rows: 24})
	return terms, sent, cancel
}

func next(t *testing.T, sent chan *takov1.TerminalOutput) *takov1.TerminalOutput {
	t.Helper()
	select {
	case out := <-sent:
		return out
	case <-time.After(5 * time.Second):
		t.Fatal("nothing was sent")
		return nil
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(what)
}

func TestTerminalKeepsKeystrokesInOrder(t *testing.T) {
	sh := newFakeShell()
	terms, sent, _ := startTerminal(t, sh, nil)
	if !next(t, sent).GetReady() {
		t.Fatal("the first message is not ready")
	}
	var want strings.Builder
	for i := range 200 {
		key := fmt.Sprintf("%d,", i)
		want.WriteString(key)
		terms.handle("t1", &takov1.TerminalInput{Data: []byte(key)})
	}
	terms.handle("t1", &takov1.TerminalInput{Cols: 120, Rows: 40})
	eventually(t, "keystrokes or the resize did not arrive in order", func() bool {
		sh.mu.Lock()
		defer sh.mu.Unlock()
		return sh.typed.String() == want.String() && len(sh.sizes) == 2 && sh.sizes[1] == "120x40"
	})

	_, _ = sh.print.Write([]byte("\xff\x00raw"))
	if out := next(t, sent); string(out.GetData()) != "\xff\x00raw" {
		t.Fatalf("output = %q", out.GetData())
	}
	sh.print.Close() // the shell exits
	if out := next(t, sent); !out.GetClosed() || out.GetExitCode() != 3 || out.GetError() != "" {
		t.Fatalf("end = %v", out)
	}
	eventually(t, "the shell was not cleaned up", sh.isClosed)
	terms.handle("t1", &takov1.TerminalInput{Data: []byte("late")}) // must not reopen or panic
	if len(terms.sessions) != 0 {
		t.Error("the session is still listed")
	}
}

func TestTerminalWaitsForTheViewer(t *testing.T) {
	sh := newFakeShell()
	terms, sent, _ := startTerminal(t, sh, nil)
	next(t, sent)
	go func() {
		chunk := make([]byte, 16<<10)
		for {
			if _, err := sh.print.Write(chunk); err != nil {
				return
			}
		}
	}()
	drain := func() (n int) {
		for {
			select {
			case out := <-sent:
				n += len(out.GetData())
			case <-time.After(200 * time.Millisecond):
				return n
			}
		}
	}
	if n := drain(); n != maxUnackedOutput {
		t.Fatalf("sent %d bytes without an ack, want %d", n, maxUnackedOutput)
	}
	terms.handle("t1", &takov1.TerminalInput{Ack: 64 << 10})
	if n := drain(); n != 64<<10 {
		t.Fatalf("sent %d bytes after an ack of %d", n, 64<<10)
	}
	terms.handle("t1", &takov1.TerminalInput{Close: true})
	eventually(t, "a waiting shell was not closed", sh.isClosed)
	if out := next(t, sent); !out.GetClosed() {
		t.Fatalf("end = %v", out)
	}
}

func TestTerminalEndsWithTheStream(t *testing.T) {
	sh := newFakeShell()
	_, sent, disconnect := startTerminal(t, sh, nil)
	next(t, sent)
	disconnect()
	eventually(t, "the shell outlived the connection to the master", sh.isClosed)
}

func TestTerminalReportsProblems(t *testing.T) {
	_, sent, _ := startTerminal(t, nil, errors.New("no shell in here"))
	if out := next(t, sent); !out.GetClosed() || out.GetError() != "no shell in here" {
		t.Fatalf("end = %v", out)
	}

	sh := newFakeShell()
	sh.blockIn = make(chan struct{})
	defer close(sh.blockIn)
	terms, sent, _ := startTerminal(t, sh, nil)
	next(t, sent)
	for range 300 { // must not block the caller, which serves every task of the node
		terms.handle("t1", &takov1.TerminalInput{Data: []byte("x")})
	}
	if out := next(t, sent); !strings.Contains(out.GetError(), "does not read its input") {
		t.Fatalf("end = %v", out)
	}
}

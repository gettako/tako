package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// dialTerminal opens a terminal on a service whose node is played by agent, which gets every
// message for the shell and answers through reply.
//
// The socket carries no session: only a ticket opens it.
func dialTerminal(t *testing.T, query string, agent func(in *takov1.TerminalInput, reply func(*takov1.TerminalOutput))) (*websocket.Conn, *alertRig) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES ('s', 'p', 'n1', 'web', 'web', 'healthy')`)
	if agent != nil {
		tasks := make(chan *takov1.MasterTask, 16)
		sess := rig.orch.RegisterAgentSession("n1", tasks)
		done := make(chan struct{})
		t.Cleanup(func() { close(done) })
		go func() {
			for {
				select {
				case <-done:
					return
				case task := <-tasks:
					if in := task.GetTerminal(); in != nil {
						agent(in, func(out *takov1.TerminalOutput) {
							sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.GetTaskId(), Result: &takov1.AgentTaskResult_TerminalOutput{TerminalOutput: out}})
						})
					}
				}
			}
		}()
	}
	srv := httptest.NewServer(rig.router)
	t.Cleanup(srv.Close)
	ws, err := openTerminalSocket(srv.URL, "s", rig.ticket("s")+"&"+query)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.Close() })
	_ = ws.SetDeadline(time.Now().Add(10 * time.Second))
	return ws, rig
}

func openTerminalSocket(server, service, query string) (*websocket.Conn, error) {
	return websocket.Dial("ws"+strings.TrimPrefix(server, "http")+"/api/v1/services/"+service+"/terminal?ticket="+query, "", server)
}

// ticket asks for a terminal ticket as an admin.
func (r *alertRig) ticket(service string) string {
	r.t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/services/"+service+"/terminal/ticket", nil)
	w := httptest.NewRecorder()
	r.router.ServeHTTP(w, req)
	var res struct{ Ticket string }
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || w.Code != http.StatusCreated || res.Ticket == "" {
		r.t.Fatalf("ticket = %d %s", w.Code, w.Body)
	}
	return res.Ticket
}

func readFrame(t *testing.T, ws *websocket.Conn) (string, terminalControl) {
	t.Helper()
	var f terminalFrame
	if err := terminalCodec.Receive(ws, &f); err != nil {
		t.Fatal(err)
	}
	var c terminalControl
	if f.text {
		_ = json.Unmarshal(f.data, &c)
		return "", c
	}
	return string(f.data), c
}

func TestTerminalBridgesBytes(t *testing.T) {
	got := make(chan *takov1.TerminalInput, 32)
	ws, _ := dialTerminal(t, "cols=100&rows=30", func(in *takov1.TerminalInput, reply func(*takov1.TerminalOutput)) {
		got <- in
		switch {
		case in.GetContainerId() != "":
			reply(&takov1.TerminalOutput{Ready: true})
		case string(in.GetData()) == "\x04":
			reply(&takov1.TerminalOutput{Data: []byte("bye")})
			reply(&takov1.TerminalOutput{Closed: true, ExitCode: 7})
		case len(in.GetData()) > 0:
			reply(&takov1.TerminalOutput{Data: append([]byte("\xff"), in.GetData()...)})
		}
	})
	if _, c := readFrame(t, ws); c.Type != "ready" {
		t.Fatalf("first frame = %+v", c)
	}
	if in := <-got; in.GetContainerId() != "tako-app-web" || in.GetCols() != 100 || in.GetRows() != 30 {
		t.Fatalf("open = %v", in)
	}

	// A lone Tab goes through as it is, without waiting for a newline.
	_ = terminalCodec.Send(ws, terminalFrame{data: []byte("\t")})
	if in := <-got; string(in.GetData()) != "\t" {
		t.Fatalf("keystroke = %v", in)
	}
	if data, _ := readFrame(t, ws); data != "\xff\t" {
		t.Fatalf("output = %q", data)
	}
	_ = terminalCodec.Send(ws, terminalFrame{text: true, data: []byte(`{"type":"ack","bytes":2}`)})
	if in := <-got; in.GetAck() != 2 {
		t.Fatalf("ack = %v", in)
	}
	_ = terminalCodec.Send(ws, terminalFrame{text: true, data: []byte(`{"type":"resize","cols":5000,"rows":50}`)})
	if in := <-got; in.GetCols() != maxTerminalSide || in.GetRows() != 50 {
		t.Fatalf("resize = %v", in)
	}

	_ = terminalCodec.Send(ws, terminalFrame{data: []byte("\x04")})
	if data, _ := readFrame(t, ws); data != "bye" {
		t.Fatalf("the last output was lost: %q", data)
	}
	if _, c := readFrame(t, ws); c.Type != "exit" || c.Code != 7 {
		t.Fatalf("end = %+v", c)
	}
}

func TestTerminalClosesTheShellWithTheBrowser(t *testing.T) {
	closed := make(chan struct{}, 1)
	ws, _ := dialTerminal(t, "", func(in *takov1.TerminalInput, reply func(*takov1.TerminalOutput)) {
		if in.GetContainerId() != "" {
			reply(&takov1.TerminalOutput{Ready: true})
		}
		if in.GetClose() {
			closed <- struct{}{}
		}
	})
	readFrame(t, ws)
	ws.Close()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the shell was left running")
	}
}

func TestTerminalSaysWhyItCannotOpen(t *testing.T) {
	expect := func(ws *websocket.Conn, want string) {
		t.Helper()
		if _, c := readFrame(t, ws); c.Type != "error" || !strings.Contains(c.Message, want) {
			t.Fatalf("got %+v, want %q", c, want)
		}
	}
	ws, _ := dialTerminal(t, "", nil)
	expect(ws, "offline")
	ws, _ = dialTerminal(t, "container=tako-app-other", func(*takov1.TerminalInput, func(*takov1.TerminalOutput)) {})
	expect(ws, "outside service scope")
	ws, _ = dialTerminal(t, "", func(_ *takov1.TerminalInput, reply func(*takov1.TerminalOutput)) {
		reply(&takov1.TerminalOutput{Closed: true, Error: "could not start a shell: no such file"})
	})
	expect(ws, "no such file")
	ws, rig := dialTerminal(t, "", func(in *takov1.TerminalInput, reply func(*takov1.TerminalOutput)) {
		if in.GetContainerId() != "" {
			reply(&takov1.TerminalOutput{Ready: true})
		}
	})
	readFrame(t, ws)
	rig.orch.UnregisterAgentSession("n1")
	expect(ws, "offline")
}

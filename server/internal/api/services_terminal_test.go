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

// #449: a shell stayed open after its session was revoked, and nothing said who had one.
func TestTerminalEndsWithItsSession(t *testing.T) {
	previous := terminalCheck
	terminalCheck = 20 * time.Millisecond
	t.Cleanup(func() { terminalCheck = previous })
	for name, end := range map[string]string{
		"revoked": `DELETE FROM user_sessions`,
		"expired": `UPDATE user_sessions SET expires_at = '2020-01-01 00:00:00+00:00'`,
		"demoted": `UPDATE users SET role = 'member'`,
	} {
		t.Run(name, func(t *testing.T) {
			closed := make(chan struct{}, 1)
			ws, rig := dialTerminal(t, "", func(in *takov1.TerminalInput, reply func(*takov1.TerminalOutput)) {
				if in.GetContainerId() != "" {
					reply(&takov1.TerminalOutput{Ready: true})
				}
				if in.GetClose() {
					closed <- struct{}{}
				}
			})
			if _, c := readFrame(t, ws); c.Type != "ready" {
				t.Fatalf("first frame = %+v", c)
			}
			time.Sleep(5 * terminalCheck)
			rig.exec(end)
			if _, c := readFrame(t, ws); c.Type != "error" || !strings.Contains(c.Message, "session ended") {
				t.Fatalf("end = %+v", c)
			}
			select {
			case <-closed:
			case <-time.After(5 * time.Second):
				t.Fatal("the shell was left running")
			}
			for _, action := range []string{"open_terminal", "close_terminal"} {
				var actor, target, metadata string
				var err error
				for range 100 { // the end is recorded once the shell is closed
					if err = rig.orch.DB().QueryRow(`SELECT actor_email, target_id, metadata FROM audit_logs WHERE action = ?`, action).Scan(&actor, &target, &metadata); err == nil {
						break
					}
					time.Sleep(20 * time.Millisecond)
				}
				if err != nil || actor != "admin@gettako.dev" || target != "s" || !strings.Contains(metadata, `"container":"tako-app-web"`) || !strings.Contains(metadata, `"nodeId":"n1"`) {
					t.Errorf("%s: actor %q target %q metadata %s (%v)", action, actor, target, metadata, err)
				}
			}
		})
	}
}

// #449
func TestARunCommandIsAuditedWithoutItsText(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES ('s', 'p', 'n1', 'web', 'web', 'healthy')`)
	rig.request(http.MethodPost, "/services/s/exec", `{"command":"login --token hunter2"}`)
	var actor, metadata string
	if err := rig.orch.DB().QueryRow(`SELECT actor_email, metadata FROM audit_logs WHERE action = 'run_command'`).Scan(&actor, &metadata); err != nil {
		t.Fatal(err)
	}
	if actor != "admin@gettako.dev" || !strings.Contains(metadata, "tako-app-web") || strings.Contains(metadata, "hunter2") {
		t.Errorf("actor %q, metadata %s", actor, metadata)
	}
}

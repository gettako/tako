package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/net/websocket"

	"gettako.dev/tako/internal/orchestrator"
)

// The terminal socket carries raw bytes in binary frames, keystrokes one way and output the other.
// Text frames are JSON control messages: {"type":"resize","cols":80,"rows":24}
// and {"type":"ack","bytes":512}, sent once that much output is drawn, from the console;
// {"type":"ready"}, {"type":"exit","code":0} and {"type":"error","message":""} from the server.
type terminalControl struct {
	Type    string `json:"type"`
	Cols    uint32 `json:"cols,omitempty"`
	Rows    uint32 `json:"rows,omitempty"`
	Bytes   uint32 `json:"bytes,omitempty"`
	Code    int    `json:"code"`
	Message string `json:"message,omitempty"`
}

type terminalFrame struct {
	data []byte
	text bool
}

var terminalCodec = websocket.Codec{
	Marshal: func(v any) ([]byte, byte, error) {
		f := v.(terminalFrame)
		if f.text {
			return f.data, websocket.TextFrame, nil
		}
		return f.data, websocket.BinaryFrame, nil
	},
	Unmarshal: func(data []byte, payloadType byte, v any) error {
		*v.(*terminalFrame) = terminalFrame{data: data, text: payloadType == websocket.TextFrame}
		return nil
	},
}

const (
	maxTerminalSide  = 1000
	maxTerminalInput = 1 << 20
)

// terminalTicket lets one admin open one terminal socket.
type terminalTicket struct{ userID, serviceID string }

var terminalTickets = newOneTime[terminalTicket](30 * time.Second)

func handleTerminalTicket(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		user, _ := GetUserFromContext(r.Context())
		RespondJSON(w, http.StatusCreated, map[string]string{
			"ticket": terminalTickets.put(terminalTicket{userID: user.ID, serviceID: srv.ID}),
		})
	}
}

// handleServiceTerminal takes a ticket and nothing else. A browser cannot set headers on a socket,
// its URL is logged, and the session cookie also comes along from pages of neighbouring subdomains.
func handleServiceTerminal(orch *orchestrator.Orchestrator) http.HandlerFunc {
	terminal := serveTerminal(orch)
	return func(w http.ResponseWriter, r *http.Request) {
		ticket, ok := terminalTickets.take(r.URL.Query().Get("ticket"))
		if !ok || ticket.serviceID != chi.URLParam(r, "id") {
			RespondError(w, http.StatusUnauthorized, "the terminal ticket is missing, used or expired")
			return
		}
		user, err := orch.Queries().GetUserByID(r.Context(), ticket.userID)
		if err != nil || user.Role != "admin" {
			RespondError(w, http.StatusForbidden, "only an admin can open a terminal")
			return
		}
		terminal.ServeHTTP(w, r)
	}
}

func serveTerminal(orch *orchestrator.Orchestrator) http.Handler {
	return websocket.Server{
		Handshake: func(*websocket.Config, *http.Request) error { return nil },
		Handler: func(ws *websocket.Conn) {
			defer ws.Close()
			ws.MaxPayloadBytes = maxTerminalInput
			control := func(c terminalControl) {
				data, _ := json.Marshal(c)
				_ = terminalCodec.Send(ws, terminalFrame{data: data, text: true})
			}
			fail := func(message string) { control(terminalControl{Type: "error", Message: message}) }

			r := ws.Request()
			srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id"))
			if err != nil {
				fail("service not found")
				return
			}
			container, err := resolveServiceContainer(srv, r.URL.Query().Get("container"))
			if err != nil {
				fail(err.Error())
				return
			}

			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			side := func(name string) uint32 {
				n, _ := strconv.ParseUint(r.URL.Query().Get(name), 10, 32)
				return uint32(min(n, maxTerminalSide))
			}
			term, err := orch.OpenTerminal(ctx, srv.NodeID, container, side("cols"), side("rows"))
			if err != nil {
				fail(err.Error())
				return
			}
			defer term.Close()
			control(terminalControl{Type: "ready"})

			go func() {
				defer cancel() // the browser is gone, so the shell goes too
				for {
					var f terminalFrame
					if err := terminalCodec.Receive(ws, &f); err != nil {
						return
					}
					if !f.text {
						if len(f.data) > 0 && term.Write(ctx, f.data) != nil {
							return
						}
						continue
					}
					var c terminalControl
					if json.Unmarshal(f.data, &c) != nil {
						continue
					}
					var err error
					switch {
					case c.Type == "ack" && c.Bytes > 0:
						err = term.Ack(ctx, c.Bytes)
					case c.Type == "resize" && c.Cols > 0 && c.Rows > 0:
						err = term.Resize(ctx, min(c.Cols, maxTerminalSide), min(c.Rows, maxTerminalSide))
					}
					if err != nil {
						return
					}
				}
			}()

			for {
				data, err := term.Read(ctx)
				if errors.Is(err, io.EOF) {
					code, problem := term.Exit()
					if problem != "" {
						fail(problem)
					} else {
						control(terminalControl{Type: "exit", Code: code})
					}
					return
				}
				if err != nil {
					if ctx.Err() == nil {
						fail(err.Error())
					}
					return
				}
				if terminalCodec.Send(ws, terminalFrame{data: data}) != nil {
					return
				}
			}
		},
	}
}

package api

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"github.com/go-chi/chi/v5"
)

// sseHeartbeat is a variable so tests need not wait for it.
var sseHeartbeat = 15 * time.Second

const sseRetry = 3 * time.Second

// registerEventsRoutes registers Server-Sent Events (SSE) streaming endpoints
// for real-time node metrics with service updates (/events/nodes) and service updates alone (/events/services).
func registerEventsRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Route("/events", func(r chi.Router) {
		// GET /api/v1/events/nodes
		r.Get("/nodes", func(w http.ResponseWriter, r *http.Request) {
			streamEvents(w, r, orch, func() (string, any, error) {
				nodes, err := orch.Queries().ListNodes(r.Context())
				if err != nil {
					return "", nil, err
				}
				counts := serviceCountsByNode(r.Context(), orch)
				items := make([]NodeResponse, 0, len(nodes))
				for _, n := range nodes {
					items = append(items, nodeResponse(r.Context(), orch, n, counts[n.ID]))
				}
				return "snapshot", items, nil
			}, map[events.EventType]string{
				events.EventNodeStatusChanged:  string(events.EventNodeStatusChanged),
				events.EventNodeIngressChanged: string(events.EventNodeIngressChanged),
				events.EventNodeMetrics:        string(events.EventNodeMetrics),
				// So that a console tab needs one stream: over HTTP/1.1 a browser opens six
				// connections to a host, for all tabs together.
				events.EventServiceUpdated: "services",
				events.EventFuguCaught:     "fugu",
				events.EventAlertsChanged:  "alerts",
				// Everything that someone changes is audited.
				events.EventAuditCreated: "changed",
			})
		})

		r.Get("/access-logs", handleStreamAccessLogs(orch))

		// GET /api/v1/events/services streams service status changes so the
		// console can refresh affected workloads without polling.
		r.Get("/services", func(w http.ResponseWriter, r *http.Request) {
			streamEvents(w, r, orch, func() (string, any, error) {
				return "ready", struct{}{}, nil
			}, map[events.EventType]string{events.EventServiceUpdated: "services"})
		})
	})
}

// openEventStream answers with a stream of events and returns what sends one. That is nil when the
// connection cannot stream.
func openEventStream(w http.ResponseWriter, r *http.Request) func(name string, payload any) bool {
	flusher, ok := w.(http.Flusher)
	if !ok {
		RespondError(w, http.StatusInternalServerError, "streaming is not supported")
		return nil
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	return func(name string, payload any) bool {
		data, err := json.Marshal(payload)
		if err == nil {
			_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data)
		}
		if err != nil {
			if r.Context().Err() == nil {
				log.Printf("[tako-server] event stream %s: %v", r.URL.Path, err)
			}
			return false
		}
		flusher.Flush()
		return true
	}
}

// streamEvents sends the first event and then every bus event that names has a stream name for. When
// it ends, the browser reconnects and starts over from the first event.
func streamEvents(w http.ResponseWriter, r *http.Request, orch *orchestrator.Orchestrator, first func() (string, any, error), names map[events.EventType]string) {
	// Before the first event is read, so that no change falls between the two.
	sub := orch.Bus().Subscribe()
	defer orch.Bus().Unsubscribe(sub)

	send := openEventStream(w, r)
	if send == nil {
		return
	}

	name, payload, err := first()
	if err != nil {
		log.Printf("[tako-server] event stream %s: %v", r.URL.Path, err)
		return
	}
	if !send(name, payload) {
		return
	}
	_, _ = fmt.Fprintf(w, "retry: %d\n\n", sseRetry.Milliseconds())
	heartbeat := time.NewTicker(sseHeartbeat)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if !send("heartbeat", struct{}{}) {
				return
			}
		case ev, ok := <-sub:
			if !ok {
				return
			}
			payload := ev.Payload
			if ev.Type == events.EventAuditCreated {
				payload = struct{}{} // the entry itself is for the audit log
			}
			if name := names[ev.Type]; name != "" && !send(name, payload) {
				return
			}
		}
	}
}

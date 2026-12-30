package api

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
)

// #321: a change while the first event is being read must not get lost, the client is told when to
// reconnect, and a quiet stream shows that it is alive.
func TestEventStreams(t *testing.T) {
	rig := newAlertRig(t)
	previous := sseHeartbeat
	sseHeartbeat = 50 * time.Millisecond
	t.Cleanup(func() { sseHeartbeat = previous })

	for _, want := range []struct {
		path  string
		first string
		event events.EventType
		name  string
	}{
		{"nodes", "snapshot", events.EventNodeStatusChanged, "node.status_changed"},
		// #367: so that a console tab needs one stream, not two.
		{"nodes", "snapshot", events.EventServiceUpdated, "services"},
		{"services", "ready", events.EventServiceUpdated, "services"},
		{"nodes", "snapshot", events.EventAlertsChanged, "alerts"},
		{"nodes", "snapshot", events.EventFuguCaught, "fugu"},
		// #428: other tabs learn of a change without polling.
		{"nodes", "snapshot", events.EventAuditCreated, "changed"},
	} {
		t.Run(want.path+" "+want.name, func(t *testing.T) {
			// Published as soon as the first event arrives, when the old handler had not subscribed yet.
			published := false
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				rig.router.ServeHTTP(&onWrite{ResponseWriter: w, do: func(chunk string) {
					if !published && strings.Contains(chunk, "event: "+want.first) {
						published = true
						rig.orch.Bus().Publish(events.Event{Type: want.event, Payload: map[string]any{"id": "x"}})
					}
				}}, r)
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/v1/events/"+want.path, nil)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			var seen []string
			for lines := bufio.NewScanner(res.Body); lines.Scan(); {
				line := lines.Text()
				if name, ok := strings.CutPrefix(line, "event: "); ok {
					seen = append(seen, name)
				} else if strings.HasPrefix(line, "retry: ") {
					seen = append(seen, "retry")
				}
				if line == "event: heartbeat" {
					break
				}
			}
			if got := strings.Join(seen, " "); got != want.first+" retry "+want.name+" heartbeat" {
				t.Fatalf("stream = %q", got)
			}
		})
	}
}

type onWrite struct {
	http.ResponseWriter
	do func(string)
}

func (w *onWrite) Write(b []byte) (int, error) {
	w.do(string(b))
	return w.ResponseWriter.Write(b)
}

func (w *onWrite) Flush() { w.ResponseWriter.(http.Flusher).Flush() }

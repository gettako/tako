package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// traefikLog is the log of the Traefik of one node.
type traefikLog struct {
	mu    sync.Mutex
	lines []string
}

// add logs a request that ended at second at and took so many seconds.
func (l *traefikLog) add(path string, at, took int) {
	base := time.Date(2026, 12, 26, 3, 0, 0, 0, time.UTC)
	end := base.Add(time.Duration(at) * time.Second)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(`%s {"StartUTC":%q,"ClientHost":"203.0.113.7","RequestMethod":"GET","RequestPath":%q,"RequestHost":"shop.example.com","DownstreamStatus":200}`,
		end.Format("2006-01-02T15:04:05.000000000Z07:00"), end.Add(-time.Duration(took)*time.Second).Format(time.RFC3339Nano), path))
}

func (l *traefikLog) tail(n int) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines[max(0, len(l.lines)-n):], "\n")
}

type accessLogEvent struct {
	id, name string
	paths    []string
}

// #414: the panel read the last 100 requests every three seconds. A stream sends each once, also
// when it is cut and goes on, and when more were logged in between than one read returns.
func TestAccessLogStreamGoesOnWhereItWasCut(t *testing.T) {
	previous := accessLogEvery
	accessLogEvery = 20 * time.Millisecond
	t.Cleanup(func() { accessLogEvery = previous })
	t.Setenv("TAKO_TRAEFIK_ACCESS_LOG", filepath.Join(t.TempDir(), "missing.log"))
	rig := newAlertRig(t)
	rig.exec(`DELETE FROM nodes`)
	rig.exec(`INSERT INTO nodes (id, name, ip_address, role, status) VALUES ('n1', 'alpha', '192.0.2.1', 'worker', 'online')`)

	logged := &traefikLog{}
	tasks := make(chan *takov1.MasterTask, 4)
	session := rig.orch.RegisterAgentSession("n1", tasks)
	t.Cleanup(func() { rig.orch.UnregisterAgentSession("n1") })
	go func() {
		for task := range tasks {
			if req := task.GetContainerLogs(); req != nil {
				session.HandleResult(&takov1.AgentTaskResult{TaskId: task.GetTaskId(), Result: &takov1.AgentTaskResult_ContainerLogsResult{
					ContainerLogsResult: &takov1.ContainerLogsResponse{Logs: logged.tail(int(req.GetTailLines()))},
				}})
			}
		}
	}()

	server := httptest.NewServer(rig.router)
	defer server.Close()
	open := func(query, header string) (next func() accessLogEvent, cut func()) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/v1/events/access-logs"+query, nil)
		if header != "" {
			req.Header.Set("Last-Event-ID", header)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		lines := bufio.NewScanner(res.Body)
		lines.Buffer(nil, 4<<20)
		next = func() accessLogEvent {
			t.Helper()
			var ev accessLogEvent
			for lines.Scan() {
				key, value, _ := strings.Cut(lines.Text(), ": ")
				switch key {
				case "id":
					ev.id = value
				case "event":
					ev.name = value
				case "data":
					var rows []TraefikAccessLogEntry
					if err := json.Unmarshal([]byte(value), &rows); err != nil {
						t.Fatal(err)
					}
					for _, row := range rows {
						ev.paths = append(ev.paths, row.Path)
					}
					slices.Reverse(ev.paths)
					return ev
				}
			}
			t.Fatalf("the stream ended: %v", lines.Err())
			return ev
		}
		return next, func() { cancel(); res.Body.Close() }
	}
	expect := func(ev accessLogEvent, name string, paths ...string) {
		t.Helper()
		if ev.name != name || !slices.Equal(ev.paths, paths) {
			t.Fatalf("got %s %v, want %s %v", ev.name, ev.paths, name, paths)
		}
	}

	logged.add("/old", 1, 0)
	next, cut := open("", "")
	first := next()
	expect(first, "snapshot", "/old")
	logged.add("/new", 10, 0)
	expect(next(), "requests", "/new")
	// It began before /new, but was logged after it.
	logged.add("/slow", 12, 9)
	last := next()
	expect(last, "requests", "/slow")
	cut()

	var missed []string
	for i := range 300 {
		path := fmt.Sprintf("/missed-%03d", i)
		missed = append(missed, path)
		logged.add(path, 20+i, 0)
	}
	for _, how := range [][2]string{{"", last.id}, {"?lastEventId=" + last.id, ""}} {
		next, cut = open(how[0], how[1])
		empty := next()
		expect(empty, "snapshot")
		if empty.id != "" {
			t.Error("the position was sent before the requests it covers")
		}
		again := next()
		expect(again, "requests", missed...)
		if again.id == "" {
			t.Error("the requests came without a position")
		}
		cut()
	}

	// A position that makes no sense starts over, and is not sent back.
	next, cut = open("?lastEventId=n1=x%0Aevent:evil", "")
	if ev := next(); ev.name != "snapshot" || len(ev.paths) != 100 || strings.Contains(ev.id, "evil") {
		t.Fatalf("got %s with %d requests, id %q", ev.name, len(ev.paths), ev.id)
	}
	cut()
}

package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

const (
	maxAccessLogTail    = 2000
	accessLogStreamTail = 200
	accessLogHistory    = 100
)

// accessLogEvery is a variable so tests need not wait for it.
var accessLogEvery = time.Second

// accessLogCursor holds, for each node, when the last line that was sent was written. A node without
// any line yet has the zero time.
type accessLogCursor map[string]time.Time

func parseAccessLogCursor(s string) accessLogCursor {
	cursor := accessLogCursor{}
	for part := range strings.SplitSeq(s, ",") {
		nodeID, stamp, _ := strings.Cut(part, "=")
		if at, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
			cursor[nodeID] = at
		}
	}
	return cursor
}

func (c accessLogCursor) String() string {
	parts := make([]string, 0, len(c))
	for nodeID, at := range c {
		parts = append(parts, nodeID+"="+at.UTC().Format(time.RFC3339Nano))
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

// next reads what the nodes logged since the last call. A node it reads for the first time has no
// new requests, only a history.
func (c accessLogCursor) next(ctx context.Context, orch *orchestrator.Orchestrator, nodes []db.Node) (history, fresh []TraefikAccessLogEntry) {
	type answer struct {
		entries []TraefikAccessLogEntry
		read    bool
	}
	answers := make([]answer, len(nodes))
	var wg sync.WaitGroup
	for i, n := range nodes {
		since, known := c[n.ID]
		wg.Go(func() {
			tail := accessLogStreamTail
			entries, read := readTraefikAccessLogs(ctx, orch, n, tail)
			// The last line sent is not among them, so there may be more before these.
			if known && read && len(entries) > 0 && oldestLine(entries).After(since) {
				if more, ok := readTraefikAccessLogs(ctx, orch, n, maxAccessLogTail); ok {
					entries, tail = more, maxAccessLogTail
				}
			}
			if slices.ContainsFunc(entries, func(e TraefikAccessLogEntry) bool { return e.LoggedAt.After(since) }) {
				markAttacks(ctx, orch, n, entries, tail)
			}
			answers[i] = answer{entries, read}
		})
	}
	wg.Wait()

	for i, n := range nodes {
		if !answers[i].read {
			continue
		}
		since, known := c[n.ID]
		last := since
		for _, e := range answers[i].entries {
			if !known {
				history = append(history, e)
			} else if e.LoggedAt.After(since) {
				fresh = append(fresh, e)
			}
			if e.LoggedAt.After(last) {
				last = e.LoggedAt
			}
		}
		c[n.ID] = last
	}
	sortNewestFirst(history)
	sortNewestFirst(fresh)
	return history[:min(len(history), accessLogHistory)], fresh
}

func oldestLine(entries []TraefikAccessLogEntry) time.Time {
	oldest := entries[0].LoggedAt
	for _, e := range entries {
		if e.LoggedAt.Before(oldest) {
			oldest = e.LoggedAt
		}
	}
	return oldest
}

// handleStreamAccessLogs sends the last requests and then each new one. The id of an event says how
// far the client has read, so that it goes on from there when it reconnects.
func handleStreamAccessLogs(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		position := r.Header.Get("Last-Event-ID")
		if position == "" {
			position = r.URL.Query().Get("lastEventId")
		}
		cursor := parseAccessLogCursor(position)

		nodes, err := orch.Queries().ListNodes(ctx)
		if err != nil {
			RespondError(w, http.StatusInternalServerError, err.Error())
			return
		}
		sendEvent := openEventStream(w, r)
		if sendEvent == nil {
			return
		}
		// The position goes with the last event of a round, once everything before it was sent.
		send := func(name string, entries []TraefikAccessLogEntry, last bool) bool {
			if entries == nil {
				entries = []TraefikAccessLogEntry{}
			}
			attachVisitorCountries(ctx, orch, entries)
			if last {
				_, _ = fmt.Fprintf(w, "id: %s\n", cursor)
			}
			return sendEvent(name, entries)
		}

		_, _ = fmt.Fprintf(w, "retry: %d\n\n", sseRetry.Milliseconds())
		heartbeat := time.NewTicker(sseHeartbeat)
		defer heartbeat.Stop()
		every := time.NewTicker(accessLogEvery)
		defer every.Stop()
		for first := true; ; first = false {
			history, fresh := cursor.next(ctx, orch, nodes)
			if ctx.Err() != nil {
				return
			}
			// The first one is sent even when it is empty: the client then knows that it is connected.
			if (first || len(history) > 0) && !send("snapshot", history, len(fresh) == 0) {
				return
			}
			if len(fresh) > 0 && !send("requests", fresh, true) {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-heartbeat.C:
				if !sendEvent("heartbeat", struct{}{}) {
					return
				}
			case <-every.C:
			}
			if latest, err := orch.Queries().ListNodes(ctx); err == nil {
				nodes = latest
			}
		}
	}
}

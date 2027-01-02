package api

import (
	"fmt"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

var attackBase = time.Date(2026, 12, 28, 3, 0, 0, 0, time.UTC)

// request is one through Fugu that began at a millisecond and took so many.
func request(path string, status, at, took int) TraefikAccessLogEntry {
	began := attackBase.Add(time.Duration(at) * time.Millisecond)
	return TraefikAccessLogEntry{
		Timestamp: began.Format(time.RFC3339Nano), LoggedAt: began.Add(time.Duration(took) * time.Millisecond), DurationMs: float64(took),
		ClientIP: "203.0.113.7", Method: "GET", Host: "shop.example.com", Path: path, StatusCode: status,
		ServiceName: "tako_fugu@file", RouterName: "shop-secure@file",
	}
}

func caught(id, path, query string, stopped bool, at int) orchestrator.FuguCaught {
	return orchestrator.FuguCaught{
		ID: id, At: attackBase.Add(time.Duration(at) * time.Millisecond), ClientIP: netip.MustParseAddr("203.0.113.7"),
		Method: "GET", Host: "shop.example.com", Path: path, Query: query, Stopped: stopped,
	}
}

func results(entries []TraefikAccessLogEntry) string {
	out := ""
	for _, e := range entries {
		if e.Fugu == nil {
			out += "- "
		} else {
			out += e.Fugu.Result + ":" + e.Fugu.ID + " "
		}
	}
	return out
}

func with(e TraefikAccessLogEntry, change func(*TraefikAccessLogEntry)) TraefikAccessLogEntry {
	change(&e)
	return e
}

func TestAttacksAreMarkedOnlyWhenTheLogsAgree(t *testing.T) {
	one := func(e TraefikAccessLogEntry) []TraefikAccessLogEntry { return []TraefikAccessLogEntry{e} }
	for name, tc := range map[string]struct {
		entries []TraefikAccessLogEntry
		events  []orchestrator.FuguCaught
		want    string
	}{
		"blocked":                           {one(request("/a?id=1", 403, 0, 5)), []orchestrator.FuguCaught{caught("e", "/a", "id=1", true, 3)}, "blocked:e "},
		"passed":                            {one(request("/a?id=1", 200, 0, 5)), []orchestrator.FuguCaught{caught("e", "/a", "id=1", false, 3)}, "passed:e "},
		"the refusal of the service itself": {one(request("/a", 403, 0, 5)), nil, "- "},
		"an answer Fugu does not give when it blocks": {one(request("/a", 200, 0, 5)), []orchestrator.FuguCaught{caught("e", "/a", "", true, 3)}, "- "},
		"another query":  {one(request("/a?id=2", 403, 0, 5)), []orchestrator.FuguCaught{caught("e", "/a", "id=1", true, 3)}, "- "},
		"another moment": {one(request("/a", 403, 0, 5)), []orchestrator.FuguCaught{caught("e", "/a", "", true, 9)}, "- "},
		"a hidden password": {
			one(request("/a?id=1&token=secret&x=2", 403, 0, 5)), []orchestrator.FuguCaught{caught("e", "/a", "id=1&token=***&x=2", true, 3)}, "blocked:e ",
		},
		"a long query": {one(request("/a?id=1&text=abcdef", 403, 0, 5)), []orchestrator.FuguCaught{caught("e", "/a", "id=1&text=ab…", true, 3)}, "blocked:e "},
		"a path that Traefik rewrote": {
			one(with(request("/api/a", 403, 0, 5), func(e *TraefikAccessLogEntry) { e.RouterName = "shop-path0-secure@file" })),
			[]orchestrator.FuguCaught{caught("e", "/a", "", true, 3)}, "blocked:e ",
		},
		"a visitor behind a trusted proxy": {
			one(with(request("/a", 403, 0, 5), func(e *TraefikAccessLogEntry) { e.ClientIP = "203.0.113.7, 198.51.100.2" })),
			[]orchestrator.FuguCaught{caught("e", "/a", "", true, 3)}, "blocked:e ",
		},
		"not through Fugu": {
			one(with(request("/a", 403, 0, 5), func(e *TraefikAccessLogEntry) { e.ServiceName = "shop@file" })),
			[]orchestrator.FuguCaught{caught("e", "/a", "", true, 3)}, "- ",
		},
		"two attacks at once": {
			[]TraefikAccessLogEntry{request("/a", 200, 0, 9), request("/a", 200, 1, 9)},
			[]orchestrator.FuguCaught{caught("e", "/a", "", false, 4), caught("f", "/a", "", false, 5)}, "passed:e passed:f ",
		},
		// A guess would be wrong half of the time.
		"an attack and a request just like it": {
			[]TraefikAccessLogEntry{request("/a", 200, 0, 9), request("/a", 200, 1, 9)},
			[]orchestrator.FuguCaught{caught("e", "/a", "", false, 4)}, "unclear:e unclear:e ",
		},
		"the answer tells them apart": {
			[]TraefikAccessLogEntry{request("/a", 403, 0, 9), request("/a", 200, 1, 9)},
			[]orchestrator.FuguCaught{caught("e", "/a", "", true, 4)}, "blocked:e - ",
		},
		"one after the other": {
			[]TraefikAccessLogEntry{request("/a", 200, 0, 5), request("/a", 200, 20, 5)},
			[]orchestrator.FuguCaught{caught("e", "/a", "", false, 22)}, "- passed:e ",
		},
		"a slow one joins two others": {
			[]TraefikAccessLogEntry{request("/a", 200, 0, 5), request("/a", 200, 20, 5), request("/a", 200, 0, 40)},
			[]orchestrator.FuguCaught{caught("e", "/a", "", false, 2), caught("f", "/a", "", false, 22)}, "unclear:e unclear:f unclear:f ",
		},
	} {
		matchCaught(tc.entries, tc.events)
		if got := results(tc.entries); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestABanMarksWhatItRefused(t *testing.T) {
	bans := []orchestrator.FuguBan{{
		ID: "ban", From: netip.MustParsePrefix("203.0.113.7/32"), Hosts: []string{"shop.example.com"},
		Since: attackBase, Until: attackBase.Add(time.Second),
	}}
	entries := []TraefikAccessLogEntry{
		request("/before", 403, -5, 1),
		request("/", 403, 10, 1),
		with(request("/other-service", 403, 11, 1), func(e *TraefikAccessLogEntry) { e.Host = "blog.example.com" }),
		with(request("/other-visitor", 403, 12, 1), func(e *TraefikAccessLogEntry) { e.ClientIP = "203.0.113.8" }),
		request("/", 200, 500, 1), // Fugu restarted and forgot the ban
		request("/private", 403, 600, 1),
		request("/after", 403, 1001, 1),
	}
	matchBans(entries, bans)
	if got, want := results(entries), "- banned:ban - - - - - "; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// It reaches a node up to a minute after it began, and requests pass until then.
func TestASharedBanMarksWhatItRefusedLater(t *testing.T) {
	entries := []TraefikAccessLogEntry{request("/", 200, 10, 1), request("/", 403, 500, 1), request("/", 403, 1001, 1)}
	matchBans(entries, []orchestrator.FuguBan{{
		ID: "ban", From: netip.MustParsePrefix("203.0.113.7/32"), Hosts: []string{"shop.example.com"},
		Since: attackBase, Until: attackBase.Add(time.Second), SharedFrom: []string{"a", "b"},
	}})
	if got, want := results(entries), "- banned:ban - "; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSameQueryDoesNotTakeStarsForAnything(t *testing.T) {
	for _, tc := range []struct {
		sent, logged string
		want         bool
	}{
		{"", "", true},
		{"a=1", "", false},
		{"a=1&b=2", "a=1", false},
		{"pw=x&b=2", "pw=***&b=2", true},
		{"pw=x&b=3", "pw=***&b=2", false},
		{"other=x", "pw=***", false},
		{"a=12345", "a=12…", true},
		{"a=92345", "a=12…", false},
	} {
		if got := sameQuery(tc.sent, tc.logged); got != tc.want {
			t.Error(fmt.Sprintf("sameQuery(%q, %q) = %v", tc.sent, tc.logged, got))
		}
	}
}

// The whole way: both logs come from the node, and an older ban from the database.
func TestTheLiveLogTellsAttacks(t *testing.T) {
	t.Setenv("TAKO_TRAEFIK_ACCESS_LOG", filepath.Join(t.TempDir(), "missing.log"))
	rig := newAlertRig(t)
	rig.exec(`DELETE FROM nodes`)
	rig.exec(`INSERT INTO nodes (id, name, ip_address, role, status) VALUES ('n1', 'alpha', '192.0.2.1', 'worker', 'online')`)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'p', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug) VALUES ('s', 'p', 'n1', 'shop', 'shop')`)
	rig.exec(`INSERT INTO service_domains (id, service_id, domain) VALUES ('d', 's', 'www.example.com')`)
	rig.exec(`INSERT INTO service_fugu (service_id, settings) VALUES ('s', '{"mode":"block","ban":"4h"}')`)

	now := time.Now().UTC().Truncate(time.Millisecond)
	rig.exec(`INSERT OR IGNORE INTO node_fugu (node_id) SELECT node_id FROM services WHERE id = 's'`)
	rig.exec(`INSERT INTO fugu_bans (id, service_id, address, host, since, until) VALUES ('old-ban', 's', '2001:db8::/64', 'shop.example.com', ?, ?)`, now.Add(-time.Hour).UnixMilli(), now.Add(3*time.Hour).UnixMilli())
	rig.exec(`INSERT INTO fugu_rules (id, position, name, action, conditions, since) VALUES
		('home', 0, 'Home', 'allow', '[[{"field":"ip","is":"in","value":"198.51.100.7/32"}]]', ?1),
		('range', 1, 'Range', 'deny', '[[{"field":"ip","is":"in","value":"198.51.100.0/24"}]]', ?1)`, now.Add(-time.Hour).UnixMilli())
	rig.exec(fmt.Sprintf(`INSERT INTO fugu_events (id, service_id, at, action, client_ip, method, host, path, rules)
		VALUES ('old-ban', 's', %d, 'banned', '2001:db8::1', 'GET', 'shop.example.com', '/', '[]')`, now.Add(-time.Hour).UnixMilli()))
	line := func(ago time.Duration, ip, host, path, service string, status int) string {
		began := now.Add(-ago)
		return fmt.Sprintf(`%s {"StartUTC":%q,"Duration":5000000,"ClientHost":%q,"RequestMethod":"GET","RequestPath":%q,"RequestHost":%q,"DownstreamStatus":%d,"ServiceName":%q}`,
			began.Add(5*time.Millisecond).Format(time.RFC3339Nano), began.Format(time.RFC3339Nano), ip, path, host, status, service)
	}
	logs := map[string]string{
		"tako-traefik": strings.Join([]string{
			line(9*time.Second, "203.0.113.7", "shop.example.com", "/?id=1", "tako_fugu@file", 403),
			line(8*time.Second, "203.0.113.7", "shop.example.com", "/", "tako_fugu@file", 403),
			line(7*time.Second, "2001:db8::2", "www.example.com", "/", "tako_fugu@file", 403),
			line(6*time.Second, "203.0.113.9", "shop.example.com", "/", "tako_fugu@file", 200),
			line(5*time.Second, "203.0.113.9", "shop.example.com", "/", "shop@file", 403),
			line(4*time.Second, "198.51.100.1", "www.example.com", "/", "tako_fugu@file", 403),
			line(3*time.Second, "198.51.100.7", "www.example.com", "/", "tako_fugu@file", 403),
		}, "\n"),
		"tako-fugu": strings.Join([]string{
			"not JSON",
			fmt.Sprintf(`{"id":"attack","ts":%q,"action":"blocked","service":"shop","client_ip":"203.0.113.7","method":"GET","host":"shop.example.com","path":"/","query":"id=1"}`, now.Add(-9*time.Second+3*time.Millisecond).Format(time.RFC3339Nano)),
			fmt.Sprintf(`{"id":"new-ban","ts":%q,"action":"banned","service":"shop","client_ip":"203.0.113.7","method":"GET","host":"shop.example.com","path":"/"}`, now.Add(-9*time.Second+3*time.Millisecond).Format(time.RFC3339Nano)),
		}, "\n"),
	}
	tasks := make(chan *takov1.MasterTask, 4)
	session := rig.orch.RegisterAgentSession("n1", tasks)
	t.Cleanup(func() { rig.orch.UnregisterAgentSession("n1") })
	go func() {
		for task := range tasks {
			if req := task.GetContainerLogs(); req != nil {
				session.HandleResult(&takov1.AgentTaskResult{TaskId: task.GetTaskId(), Result: &takov1.AgentTaskResult_ContainerLogsResult{
					ContainerLogsResult: &takov1.ContainerLogsResponse{Logs: logs[req.GetContainerId()]},
				}})
			}
		}
	}()

	nodes, err := rig.orch.Queries().ListNodes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	history, _ := accessLogCursor{}.next(t.Context(), rig.orch, nodes)
	if got, want := results(history), "- banned:range - - banned:old-ban banned:new-ban blocked:attack "; got != want {
		t.Errorf("newest first: got %q, want %q", got, want)
	}

	list, err := rig.orch.FuguEvents(t.Context(), orchestrator.FuguFilter{ID: "old-ban"}, 50)
	if err != nil || len(list) != 1 || list[0].ID != "old-ban" {
		t.Errorf("one event by its ID: got %v, %v", list, err)
	}
	if list, _ = rig.orch.FuguEvents(t.Context(), orchestrator.FuguFilter{ID: "none"}, 50); len(list) != 0 {
		t.Errorf("an unknown ID: got %v", list)
	}
}

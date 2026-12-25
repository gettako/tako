package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// #425: a filtered list was not paginated and carried every log line, twice, on each poll.
func TestDeploymentListsAreShortAndWithoutLogs(t *testing.T) {
	rig, id, _, _ := liveService(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := rig.orch.DB().Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DELETE FROM deployments`)
	exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 30)
		INSERT INTO deployments (id, service_id, commit_hash, commit_message, branch, author, status, url, steps, logs, duration_ms, started_at, created_at)
		SELECT printf('dep-%02d', i), ?, 'c', 'm', 'main', 'a', 'failed', '',
			'[{"name":"Build","status":"failed","durationMs":5,"logs":["secret line","last line"]}]', '[10:00:00] [Build] secret line', 1,
			datetime('2026-01-01', i || ' minutes'), datetime('2026-01-01', i || ' minutes') FROM n`, id)

	list := func(path string) []map[string]any {
		t.Helper()
		code, body := rig.request(http.MethodGet, path, "")
		var deps []map[string]any
		if err := json.Unmarshal([]byte(body), &deps); code != http.StatusOK || err != nil {
			t.Fatalf("%s = %d %s", path, code, body)
		}
		if strings.Contains(body, "secret line") {
			t.Errorf("%s carries the logs", path)
		}
		if !strings.Contains(body, "last line") {
			t.Errorf("%s lost what each step did last", path)
		}
		return deps
	}
	for _, path := range []string{
		"/api/v1/deployments?serviceId=" + id,
		"/api/v1/deployments?status=failed",
		"/api/v1/services/" + id + "/deployments",
	} {
		if deps := list(path); len(deps) != 10 || deps[0]["id"] != "dep-30" {
			t.Errorf("%s = %d deployments, first %v", path, len(deps), deps[0]["id"])
		}
		next := path + "?limit=20&offset=20"
		if strings.Contains(path, "?") {
			next = path + "&limit=20&offset=20"
		}
		if deps := list(next); len(deps) != 10 || deps[0]["id"] != "dep-10" {
			t.Errorf("%s = %d deployments, first %v", next, len(deps), deps[0]["id"])
		}
	}

	exec(`UPDATE deployments SET status = 'building' WHERE id = 'dep-30'`)
	if deps := list("/api/v1/deployments/queue"); len(deps) != 1 {
		t.Errorf("queue = %d deployments", len(deps))
	}
	if code, body := rig.request(http.MethodGet, "/api/v1/services", ""); code != http.StatusOK || strings.Contains(body, "secret line") {
		t.Errorf("the service list = %d and carries the logs", code)
	}
	// One deployment still has them.
	if code, body := rig.request(http.MethodGet, "/api/v1/deployments/dep-30", ""); code != http.StatusOK || strings.Count(body, "secret line") != 2 {
		t.Errorf("detail = %d %s", code, body)
	}
	if code, body := rig.request(http.MethodGet, "/api/v1/services/"+id, ""); code != http.StatusOK || !strings.Contains(body, "[Build] secret line") {
		t.Errorf("the service lost the log of its last deployment: %d", code)
	}
}

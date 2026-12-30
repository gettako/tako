package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/storetest"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestAuditLogsAPI(t *testing.T) {
	db, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer db.Close()

	if err := storetest.Migrate(db); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(db, bus, "test-secret")
	router := newTestRouter(t, db, orch)

	// 1. Initially empty audit logs
	req := httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w.Code)
	}

	var logs []AuditLogResponse
	if err := json.Unmarshal(w.Body.Bytes(), &logs); err != nil {
		t.Fatalf("failed to decode json: %v", err)
	}
	if len(logs) != 0 {
		t.Fatalf("expected 0 audit logs, got %d", len(logs))
	}

	// 2. Create project -> should record audit log
	projBody, _ := json.Marshal(CreateProjectRequest{
		Name:        "Test App Project",
		Slug:        "test-app",
		Description: "Testing audit log integration",
	})
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/projects", bytes.NewReader(projBody))
	req2.Header.Set("Content-Type", "application/json")
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, req2)
	if w2.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", w2.Code, w2.Body.String())
	}

	// 3. Verify audit log was recorded
	req3 := httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs", nil)
	w3 := httptest.NewRecorder()
	router.ServeHTTP(w3, req3)

	if w3.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w3.Code)
	}

	var updatedLogs []AuditLogResponse
	if err := json.Unmarshal(w3.Body.Bytes(), &updatedLogs); err != nil {
		t.Fatalf("failed to decode json: %v", err)
	}
	if len(updatedLogs) != 1 {
		t.Fatalf("expected 1 audit log, got %d", len(updatedLogs))
	}

	if updatedLogs[0].Action != "create_project" {
		t.Errorf("expected action 'create_project', got %s", updatedLogs[0].Action)
	}
	if updatedLogs[0].TargetType != "project" {
		t.Errorf("expected targetType 'project', got %s", updatedLogs[0].TargetType)
	}
	if updatedLogs[0].TargetName != "Test App Project" {
		t.Errorf("expected targetName 'Test App Project', got %s", updatedLogs[0].TargetName)
	}
}

func TestAuditLogsIPRecordingAndNoThirdPartyAvatar(t *testing.T) {
	db, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer db.Close()

	if err := storetest.Migrate(db); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	bus := events.NewBus()
	orch := orchestrator.New(db, bus, "test-secret")
	router := newTestRouter(t, db, orch)

	// 1. Trigger action with X-Forwarded-For header
	projBody, _ := json.Marshal(CreateProjectRequest{
		Name: "Frontend App",
		Slug: "frontend-app",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/projects", bytes.NewReader(projBody))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "10.0.0.1:5555" // trusted proxy
	req.Header.Set("X-Forwarded-For", "203.0.113.50, 10.0.0.1")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", w.Code, w.Body.String())
	}

	// 2. Fetch audit logs and verify IP Address & Avatar URL
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs", nil)
	getW := httptest.NewRecorder()
	router.ServeHTTP(getW, getReq)
	if getW.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", getW.Code)
	}

	var logs []AuditLogResponse
	if err := json.Unmarshal(getW.Body.Bytes(), &logs); err != nil {
		t.Fatalf("failed to decode audit logs: %v", err)
	}
	if len(logs) != 1 {
		t.Fatalf("expected 1 audit log, got %d", len(logs))
	}

	// Verify IP was captured from X-Forwarded-For
	if logs[0].IPAddress != "203.0.113.50" {
		t.Errorf("expected IP '203.0.113.50', got '%s'", logs[0].IPAddress)
	}

	// Without an uploaded avatar the actor has no image URL: the console draws initials and
	// nothing points at a third party.
	if logs[0].Actor.AvatarURL != "" {
		t.Errorf("expected no AvatarURL without an upload, got %s", logs[0].Actor.AvatarURL)
	}
}

// #334: only the server writes the audit log, and says itself what an entry is about and how it went.
func TestAuditLogIsWrittenByTheServerOnly(t *testing.T) {
	rig := newSnapshotRig(t)
	entries := func() []AuditLogResponse {
		t.Helper()
		var logs []AuditLogResponse
		if _, body := rig.request(http.MethodGet, "/api/v1/audit-logs", ""); json.Unmarshal([]byte(body), &logs) != nil {
			t.Fatalf("audit log = %s", body)
		}
		return logs
	}
	if code, _ := rig.request(http.MethodPost, "/api/v1/audit-logs", `{"action":"delete_user","targetType":"user"}`); code != http.StatusMethodNotAllowed || len(entries()) != 0 {
		t.Fatalf("a forged entry = %d, log %+v", code, entries())
	}

	// What the console used to report itself.
	srv := rig.service("none")
	rig.agent(func(*takov1.MasterTask) *takov1.AgentTaskResult { return actionResult(true, "") })
	path := "/api/v1/services/" + srv.ID
	for _, step := range []struct{ body, action, changed string }{
		{`{"action":"restart"}`, "restart_service", ""},
		{`{"action":"stop"}`, "stop_service", ""},
		{`{"action":"start"}`, "start_service", ""},
		{`{"cpuLimit":0.5}`, "update_service", "settings"},
		{`{"domains":[{"domain":"a.example.com"}],"name":"web"}`, "update_service", "domains, settings"},
	} {
		if code, body := rig.request(http.MethodPatch, path, step.body); code != http.StatusOK {
			t.Fatalf("%s = %d %s", step.body, code, body)
		}
		last := slices.MaxFunc(entries(), func(a, b AuditLogResponse) int { return strings.Compare(a.ID, b.ID) })
		changed, _ := last.Metadata["changed"].(string)
		if last.Action != step.action || changed != step.changed || last.TargetID != srv.ID || last.Category != "deployment" || last.Status != "success" {
			t.Errorf("%s left %+v", step.body, last)
		}
	}

	// Entries from before: one the console wrote about a failure, one the server did.
	for _, in := range []orchestrator.AuditLogInput{
		{Action: "2FA Disabled", TargetType: "security", Metadata: map[string]any{"status": "failure"}},
		{Action: "create_service_backup", TargetType: "service", Metadata: map[string]any{"error": "no space left"}},
		{Action: "update_user_role", TargetType: "user"},
	} {
		if _, err := rig.orch.RecordAudit(context.Background(), in); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]string{"2FA Disabled": "security failure", "create_service_backup": "deployment failure", "update_user_role": "security success"}
	for _, e := range entries() {
		if w, ok := want[e.Action]; ok && w != e.Category+" "+e.Status {
			t.Errorf("%s = %s %s, want %s", e.Action, e.Category, e.Status, w)
		}
	}
}

// #424: only the latest 200 entries could be searched, so an older event looked as if it never
// happened.
func TestAuditLogFiltersReachOldEntries(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`DELETE FROM audit_logs`)
	add := `INSERT INTO audit_logs (id, actor_id, actor_name, actor_email, action, target_type, target_id, target_name, metadata, timestamp)
		VALUES (?, ?, ?, '', ?, ?, 'x', ?, ?, ?)`
	rig.exec(add, "old-user", "usr-1", "Budi", "delete_project", "project", "Old_Shop", `{}`, "2026-01-01 00:00:00")
	rig.exec(add, "old-agent", "", "agent n1", "node_offline", "node", "n1", `{"error":null}`, "2026-01-02 00:00:00")
	rig.exec(add, "old-broken", "system", "system", "restore", "backup", "daily", `not json`, "2026-01-03 00:00:00")
	rig.exec(add, "old-console", "github", "github", "deploy_service", "service", "api", `{"status":"failure","reason":"Disk 100% full"}`, "2026-01-04 00:00:00")
	rig.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 250)
		INSERT INTO audit_logs (id, actor_id, actor_name, actor_email, action, target_type, target_id, target_name, metadata, timestamp)
		SELECT 'new-'||i, 'usr-2', 'Sari', '', 'update_settings', 'user', 'x', 'x', '{}', '2026-02-01 00:00:00' FROM n`)

	for query, want := range map[string]string{
		"search=old_shop":                "old-user",
		"search=BUDI":                    "old-user",
		"search=Deploy+service":          "old-console",
		"search=100%25+full":             "old-console",
		"category=project":               "old-user",
		"category=config":                "old-broken",
		"category=deployment":            "old-console",
		"actorType=agent":                "old-agent",
		"actorType=system":               "old-console,old-broken",
		"status=failure":                 "old-console,old-agent",
		"status=failure&category=node":   "old-agent",
		"category=config&status=failure": "",
		"actorType=user&search=project":  "old-user",
		"actorId=usr-1":                  "old-user",
		"actorId=nobody":                 "",
	} {
		code, body := rig.snapshotRig.request(http.MethodGet, "/api/v1/audit-logs?limit=200&"+query, "")
		var logs []AuditLogResponse
		if err := json.Unmarshal([]byte(body), &logs); code != http.StatusOK || err != nil {
			t.Fatalf("%s = %d %s", query, code, body)
		}
		var ids []string
		for _, l := range logs {
			ids = append(ids, l.ID)
		}
		if got := strings.Join(ids, ","); len(ids) > 5 || got != want {
			t.Errorf("%s = %d entries, want %q", query, len(ids), want)
		}
	}
	for _, query := range []string{"category=nope", "actorType=nope", "status=nope"} {
		if code, _ := rig.snapshotRig.request(http.MethodGet, "/api/v1/audit-logs?"+query, ""); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", query, code)
		}
	}
}

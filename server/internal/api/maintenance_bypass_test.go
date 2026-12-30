package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
)

func TestMaintenanceBypassLifecycle(t *testing.T) {
	if os.Getenv("TAKO_TEST_MAINTENANCE") != "1" {
		t.Setenv("TAKO_TEST_MAINTENANCE", "1")
		t.Setenv("TAKO_ENCRYPTION_KEY", "throwaway-maintenance-link-test-key")
		cmd := exec.Command(os.Args[0], "-test.run=^TestMaintenanceBypassLifecycle$")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	ctx := context.Background()
	rig, service, refuse, _ := liveService(t)
	path := "/api/v1/services/" + service + "/maintenance-bypasses"
	const body = `{"domainId":"dom-1"}`
	if code, _ := rig.request(http.MethodPost, path, body); code != http.StatusConflict {
		t.Fatalf("link while maintenance is off = %d", code)
	}
	setMaintenance := func(on string) {
		t.Helper()
		if code, body := rig.request(http.MethodPatch, "/api/v1/services/"+service, `{"maintenanceMode":`+on+`}`); code != http.StatusOK {
			t.Fatalf("maintenance %s = %d %s", on, code, body)
		}
	}
	setMaintenance("true")
	member, err := rig.orch.Queries().CreateUser(ctx, db.CreateUserParams{
		ID: "test-member", Name: "Member", Email: "member@example.com", Role: "member",
	})
	if err != nil {
		t.Fatal(err)
	}
	rig.orch.RegisterUserSession("test-member-session", member)
	for method, target := range map[string]string{http.MethodGet: path, http.MethodPost: path, http.MethodDelete: path + "/link"} {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer test-member-session")
		w := httptest.NewRecorder()
		rig.router.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("member %s = %d", method, w.Code)
		}
	}
	refuse("maintenance-bypass-path-probe")
	if code, _ := rig.request(http.MethodPost, path, body); code != http.StatusBadGateway {
		t.Fatalf("old agent = %d", code)
	}
	refuse("")
	create := func() (orchestrator.MaintenanceBypass, string) {
		t.Helper()
		code, answer := rig.request(http.MethodPost, path, body)
		if code != http.StatusCreated {
			t.Fatalf("create = %d %s", code, answer)
		}
		var link orchestrator.MaintenanceBypass
		if err := json.Unmarshal([]byte(answer), &link); err != nil {
			t.Fatal(err)
		}
		entry, err := url.Parse(link.URL)
		if err != nil || entry.Host != "one.example.com" || entry.Scheme != "https" ||
			entry.Path != "/.tako/bypass" || entry.RawQuery != "" || len(entry.Fragment) != 22 {
			t.Fatalf("bad maintenance URL: %v", err)
		}
		if left := time.Until(link.ExpiresAt); left < 6*time.Hour-time.Second*2 || left > 6*time.Hour {
			t.Fatalf("link has %v left", left)
		}
		return link, entry.Fragment
	}
	check := func(node, slug, host, credential string, redeem, allowed bool) string {
		t.Helper()
		cookie, expires, err := rig.orch.CheckMaintenanceBypass(ctx, node, slug, host, credential, redeem)
		if err != nil || (cookie != "") != allowed || (expires != 0) != allowed {
			t.Fatalf("maintenance access allowed = %t, want %t, err %v", cookie != "", allowed, err)
		}
		return cookie
	}
	link, token := create()
	_, archive, _, err := createSnapshotArchive(ctx, rig.orch, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	pathToDB := filepath.Join(t.TempDir(), "check.db")
	if _, err := extractSnapshotDB(archive, pathToDB); err != nil {
		t.Fatal(err)
	}
	snap, err := store.OpenDB(pathToDB)
	if err != nil {
		t.Fatal(err)
	}
	defer snap.Close()
	var archivedLinks int
	if err := snap.QueryRow("SELECT count(*) FROM maintenance_bypass_links").Scan(&archivedLinks); err != nil || archivedLinks != 0 {
		t.Fatalf("snapshot kept %d maintenance links: %v", archivedLinks, err)
	}
	if code, list := rig.request(http.MethodGet, path, ""); code != 200 || strings.Contains(list, token) || !strings.Contains(list, link.ID) {
		t.Fatalf("bad list status or disclosure: %d", code)
	}
	check("node-b", "other", "one.example.com", token, true, false)
	check("other-node", "store", "one.example.com", token, true, false)
	check("node-b", "store", "other.example.com", token, true, false)
	check("node-b", "store", "one.example.com", token, false, false)
	cookie := check("node-b", "store", "one.example.com", token, true, true)
	check("node-b", "store", "one.example.com", cookie, false, true)
	if code, body := rig.request(http.MethodDelete, path+"/"+link.ID, ""); code != 204 {
		t.Fatalf("revoke = %d %s", code, body)
	}
	check("node-b", "store", "one.example.com", cookie, false, false)
	check("node-b", "store", "one.example.com", token, true, false)
	var audit string
	if err := rig.orch.DB().QueryRow(`SELECT group_concat(action || ':' || metadata) FROM audit_logs WHERE action LIKE '%_maintenance_bypass'`).Scan(&audit); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"create", "use", "revoke"} {
		if !strings.Contains(audit, action+"_maintenance_bypass:") {
			t.Errorf("missing %s audit", action)
		}
	}
	if strings.Contains(audit, token) || strings.Contains(audit, cookie) {
		t.Fatal("audit exposed a credential")
	}
	// A link of before the short tokens opens until it expires.
	old, _ := create()
	rig.exec("UPDATE maintenance_bypass_links SET token_hash = '' WHERE id = ?", old.ID)
	signed := security.SignMaintenanceAccess("link", old.ID, service, "one.example.com")
	check("node-b", "store", "one.example.com", signed, true, true)
	check("node-b", "store", "one.example.com", signed[:len(signed)-1]+"!", true, false)
	check("node-b", "store", "one.example.com", "", true, false)
	expired, token := create()
	cookie = check("node-b", "store", "one.example.com", token, true, true)
	rig.exec("UPDATE maintenance_bypass_links SET expires_at = ? WHERE id = ?", time.Now().Unix()-1, expired.ID)
	check("node-b", "store", "one.example.com", cookie, false, false)
	_, token = create()
	cookie = check("node-b", "store", "one.example.com", token, true, true)
	setMaintenance("false")
	setMaintenance("true")
	check("node-b", "store", "one.example.com", token, true, false)
	check("node-b", "store", "one.example.com", cookie, false, false)
}

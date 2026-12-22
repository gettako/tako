package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

func (r hubRig) audits(action string) []db.AuditLog {
	r.t.Helper()
	all, err := r.orch.Queries().ListAuditLogs(context.Background(), db.ListAuditLogsParams{Limit: 200})
	if err != nil {
		r.t.Fatal(err)
	}
	var found []db.AuditLog
	for _, a := range all {
		if a.Action == action {
			found = append(found, a)
		}
	}
	return found
}

// #310: entries name who acted, not an invented administrator.
func TestAuditNamesTheSignedInUser(t *testing.T) {
	r := newHubRig(t)
	user, err := r.orch.Queries().CreateUser(context.Background(), db.CreateUserParams{ID: "usr_ops", Name: "Ops", Email: "ops@example.com", PasswordHash: "x", Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	r.orch.RegisterUserSession("ops-token", user)
	if code, body := r.call(http.MethodPost, "/api/v1/projects", `{"name":"Shop"}`, "Authorization", "Bearer ops-token"); code != http.StatusCreated {
		t.Fatalf("create project = %d %s", code, body)
	}
	got := r.audits("create_project")
	if len(got) != 1 || got[0].ActorID != "usr_ops" || got[0].ActorName != "Ops" || got[0].ActorEmail != "ops@example.com" || got[0].IpAddress != "192.0.2.1" {
		t.Fatalf("audit = %+v", got)
	}
}

// #310: one push is one entry, made by GitHub.
func TestAuditOfAPushNamesGitHubOnce(t *testing.T) {
	r := newHubRig(t)
	r.connect()
	r.gitService("web", "acme/web")
	if code, body := r.push("acme/web"); code != http.StatusOK || !r.deployed("web") {
		t.Fatalf("push = %d %s", code, body)
	}
	got := append(r.audits("deploy_service"), r.audits("github_push_deploy")...)
	if len(got) != 1 || got[0].ActorID != "github" || got[0].ActorName != "GitHub" || got[0].ActorEmail != "" || got[0].IpAddress != "192.0.2.1" {
		t.Fatalf("audit = %+v", got)
	}
}

// #310: background work is Tako's own and has no source address; a request without a session has one.
func TestAuditWithoutAUser(t *testing.T) {
	r := newHubRig(t)
	if _, err := r.orch.RecordAudit(context.Background(), orchestrator.AuditLogInput{Action: "autoscaled_up"}); err != nil {
		t.Fatal(err)
	}
	if got := r.audits("autoscaled_up"); got[0].ActorID != "system" || got[0].ActorName != "Tako" || got[0].ActorEmail != "" || got[0].IpAddress != "" {
		t.Fatalf("background audit = %+v", got[0])
	}
	if code, body := r.call(http.MethodGet, "/api/v1/audit-logs", ""); code != http.StatusOK || !strings.Contains(body, `"ipAddress":""`) {
		t.Fatalf("the API invents an address: %d %s", code, body)
	}
	ctx := context.WithValue(context.Background(), orchestrator.ClientIPContextKey, "203.0.113.7")
	if _, err := r.orch.RecordAudit(ctx, orchestrator.AuditLogInput{Action: "some_action"}); err != nil {
		t.Fatal(err)
	}
	if got := r.audits("some_action"); got[0].ActorID != "anonymous" || got[0].IpAddress != "203.0.113.7" {
		t.Fatalf("audit without a session = %+v", got[0])
	}
}

// #310: whoever accepts an invitation has no session yet, but is known.
func TestAuditOfAnAcceptedInvitationNamesTheNewUser(t *testing.T) {
	r := newHubRig(t)
	if _, err := r.orch.Queries().SetSetting(context.Background(), db.SetSettingParams{Key: "user_invites", Value: `[{"token":"invite-token","email":"dana@example.com","role":"member"}]`}); err != nil {
		t.Fatal(err)
	}
	if code, body := r.call(http.MethodPost, "/api/v1/auth/invite/accept", `{"token":"invite-token","email":"dana@example.com","name":"Dana","password":"long-enough-1"}`, "X-No-Auth", "true"); code != http.StatusOK {
		t.Fatalf("accept = %d %s", code, body)
	}
	got := r.audits("accept_invite")
	if len(got) != 1 || got[0].ActorID != got[0].TargetID || got[0].ActorName != "Dana" || got[0].ActorEmail != "dana@example.com" || got[0].IpAddress != "192.0.2.1" {
		t.Fatalf("audit = %+v", got)
	}
}

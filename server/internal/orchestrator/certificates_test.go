package orchestrator

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gettako.dev/tako/internal/events"
	"gettako.dev/tako/internal/store"
	"gettako.dev/tako/internal/store/db"
	"gettako.dev/tako/internal/store/storetest"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestCertificateStatus(t *testing.T) {
	now := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	for name, tc := range map[string]struct {
		lifetime, left time.Duration
		problem, fail  string
		want           string
		days           int
	}{
		"fresh":                            {90 * day, 60 * day, "", "", CertValid, 60},
		"should have been renewed":         {90 * day, 20 * day, "", "", CertRenewalLate, 20},
		"close to expiry":                  {90 * day, 14 * day, "", "", CertExpiring, 14},
		"expired":                          {90 * day, -time.Hour, "", "", CertExpired, 0},
		"six day certificate, still new":   {6 * day, 4 * day, "", "", CertValid, 4},
		"six day certificate, not renewed": {6 * day, 1 * day, "", "", CertExpiring, 1},
		"fallback":                         {365 * day, 300 * day, "default", "", CertDefault, 300},
		"last check failed":                {90 * day, 60 * day, "", "timeout", CertUnchecked, 60},
		"last check failed, now expired":   {90 * day, -day, "", "timeout", CertExpired, 0},
	} {
		until := now.Add(tc.left)
		got := certificateRow{
			notBefore: until.Add(-tc.lifetime).Format(time.RFC3339), notAfter: until.Format(time.RFC3339),
			problem: tc.problem, fail: tc.fail,
		}.certificate(now)
		if got.Status != tc.want || got.DaysLeft != tc.days {
			t.Errorf("%s: %s, %d days; want %s, %d", name, got.Status, got.DaysLeft, tc.want, tc.days)
		}
	}
	if got := (certificateRow{fail: "no route"}).certificate(now); got.Status != CertUnchecked || got.Error != "no route" {
		t.Errorf("never read: %+v", got)
	}
}

func TestCertificateWatcher(t *testing.T) {
	ctx := context.Background()
	conn, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := storetest.Migrate(conn); err != nil {
		t.Fatal(err)
	}
	o := New(conn, events.NewBus(), "test-secret")
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	exec(`INSERT INTO nodes (id, name, ip_address, role) VALUES ('n', 'n', '10.0.0.1', 'worker')`)
	exec(`INSERT INTO services (id, project_id, node_id, name, slug, type) VALUES ('s', 'p', 'n', 'web', 'web', 'app')`)
	for _, d := range []struct {
		name string
		ssl  int64
	}{{"a.example.com", 1}, {"plain.example.com", 0}, {"web-10-0-0-1.sslip.io", 1}} {
		if _, err := o.queries.CreateServiceDomain(ctx, db.CreateServiceDomainParams{ID: d.name, ServiceID: "s", Domain: d.name, Ssl: d.ssl, Port: 80, Path: "/", InternalPath: "/"}); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Now().UTC().Truncate(time.Second)
	var mu sync.Mutex
	expires := now.Add(10 * 24 * time.Hour)
	var asked []string
	tasks := make(chan *takov1.MasterTask, 8)
	sess := o.RegisterAgentSession("n", tasks)
	go func() {
		for task := range tasks {
			payload, ok := strings.CutPrefix(task.GetContainerAction().GetAction(), "certificate-check:")
			mu.Lock()
			if ok {
				asked = append(asked, payload)
			}
			raw, _ := json.Marshal([]map[string]any{{"domain": "a.example.com", "issuer": "R11", "notBefore": expires.Add(-90 * 24 * time.Hour), "notAfter": expires}})
			mu.Unlock()
			sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.TaskId, Result: &takov1.AgentTaskResult_ContainerActionResult{
				ContainerActionResult: &takov1.ContainerActionResponse{Success: true, Message: string(raw)},
			}})
		}
	}()

	refuse := true
	var alerts []string
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if refuse {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		b, _ := io.ReadAll(r.Body)
		alerts = append(alerts, string(b))
	}))
	defer hook.Close()

	run := func(at time.Time) {
		o.checkCertificates(ctx, at)
		o.notifyCertificates(ctx, at)
	}

	run(now)
	if len(asked) != 1 || asked[0] != `["a.example.com"]` {
		t.Fatalf("only the TLS domain needs a check, asked %v", asked)
	}
	if c := o.DomainCertificates(ctx)["a.example.com"]; c.Status != CertExpiring || c.Issuer != "R11" {
		t.Fatalf("certificate = %+v", c)
	}

	// No channel, then a channel that fails: the alert stays due.
	exec(`INSERT OR REPLACE INTO cluster_settings (key, value) VALUES ('platform_settings', ?)`, `{"notificationsEnabled":true,"slackWebhook":"`+hook.URL+`"}`)
	run(now)
	refuse = false
	run(now.Add(5 * time.Minute))
	run(now.Add(10 * time.Minute))
	if len(alerts) != 1 || !strings.Contains(alerts[0], "a.example.com expires in") {
		t.Fatalf("want one alert at the threshold, got %v", alerts)
	}
	mu.Lock()
	expires = now.Add(-time.Hour)
	mu.Unlock()
	run(now)
	run(now)
	if len(alerts) != 2 || !strings.Contains(alerts[1], "has expired") {
		t.Fatalf("want one more alert on expiry, got %v", alerts)
	}

	// Renewed: healthy again, left alone until the recheck is due, and able to alert next time.
	mu.Lock()
	expires = now.Add(89 * 24 * time.Hour)
	mu.Unlock()
	run(now)
	before := len(asked)
	run(now)
	if len(asked) != before {
		t.Error("a valid certificate was checked again right away")
	}
	run(now.Add(80 * 24 * time.Hour))
	if len(alerts) != 3 {
		t.Errorf("a renewed certificate must alert again when it nears expiry: %v", alerts)
	}
}

// #280: a channel that keeps failing must not make the healthy one repeat the alert.
func TestCertificateAlertRepeatsOnlyWhereItFailed(t *testing.T) {
	ctx := context.Background()
	conn, err := store.OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := storetest.Migrate(conn); err != nil {
		t.Fatal(err)
	}
	o := New(conn, events.NewBus(), "test-secret")
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	exec(`INSERT INTO nodes (id, name, ip_address, role) VALUES ('n', 'n', '10.0.0.1', 'worker')`)
	exec(`INSERT INTO services (id, project_id, node_id, name, slug, type) VALUES ('s', 'p', 'n', 'web', 'web', 'app')`)
	exec(`INSERT INTO service_domains (id, service_id, domain, ssl, port, path) VALUES ('d', 's', 'a.example.com', 1, 80, '/')`)
	exec(`INSERT INTO domain_certificates (domain, service_id, not_before, not_after, checked_at) VALUES ('a.example.com', 's', ?, ?, ?)`,
		now.Add(-80*24*time.Hour).Format(time.RFC3339), now.Add(10*24*time.Hour).Format(time.RFC3339), now.Format(time.RFC3339))

	discord, slack, slackWorks := 0, 0, false
	healthy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { discord++ }))
	defer healthy.Close()
	revoked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		slack++
		if !slackWorks {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer revoked.Close()

	// Nobody can hear it yet, so it stays due.
	o.notifyCertificates(ctx, now)
	exec(`INSERT OR REPLACE INTO cluster_settings (key, value) VALUES ('platform_settings', ?)`,
		`{"notificationsEnabled":true,"discordWebhook":"`+healthy.URL+`","slackWebhook":"`+revoked.URL+`"}`)
	for range 288 { // a day of five-minute checks
		o.notifyCertificates(ctx, now)
		now = now.Add(5 * time.Minute)
	}
	if discord != 1 {
		t.Errorf("the healthy channel got %d alerts, want 1", discord)
	}
	if slack < 24 || slack > 60 {
		t.Errorf("the failing channel was tried %d times in a day, want a pause of up to 30 minutes", slack)
	}
	slackWorks, slack = true, 0
	for range 24 {
		o.notifyCertificates(ctx, now)
		now = now.Add(5 * time.Minute)
	}
	if discord != 1 || slack != 1 {
		t.Errorf("after the repair: Discord %d, Slack %d alerts, want one each", discord, slack)
	}
}

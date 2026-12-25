package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"gettako.dev/tako/internal/store/db"
)

// #417: a session in a URL ends up in the logs of the server, of Traefik and of every proxy between.
func TestSessionInTheURLIsNoAuth(t *testing.T) {
	rig := newAlertRig(t)
	admin, err := rig.orch.Queries().GetUserByEmail(context.Background(), "admin@gettako.dev")
	if err != nil {
		t.Fatal(err)
	}
	rig.orch.RegisterUserSession("live-session", admin)
	get := func(path, cookie string) int {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-No-Auth", "true")
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: cookie})
		}
		w := httptest.NewRecorder()
		rig.router.ServeHTTP(w, req)
		return w.Code
	}
	for _, path := range []string{"/api/v1/auth/me", "/api/v1/services", "/api/v1/nodes"} {
		if code := get(path+"?token=live-session", ""); code != http.StatusUnauthorized {
			t.Errorf("%s with the session in the URL = %d, want 401", path, code)
		}
		if code := get(path, "live-session"); code != http.StatusOK {
			t.Errorf("%s with the session cookie = %d, want 200", path, code)
		}
	}
}

// expire makes one value too old to take.
func (o *oneTime[T]) expire(id string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	item := o.items[id]
	item.expires = time.Now().Add(-time.Second)
	o.items[id] = item
}

func TestTerminalTicketOpensOneSocket(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	for _, id := range []string{"s", "other"} {
		rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES (?, 'p', 'n1', ?, ?, 'healthy')`, id, id, id)
	}
	ctx := context.Background()
	admin, err := rig.orch.Queries().GetUserByEmail(ctx, "admin@gettako.dev")
	if err != nil {
		t.Fatal(err)
	}
	member, err := rig.orch.Queries().CreateUser(ctx, db.CreateUserParams{ID: "mira", Name: "Mira", Email: "mira@example.com", PasswordHash: "x", Role: "member"})
	if err != nil {
		t.Fatal(err)
	}
	rig.orch.RegisterUserSession("live-session", admin)
	rig.orch.RegisterUserSession("member-session", member)
	srv := httptest.NewServer(rig.router)
	t.Cleanup(srv.Close)
	open := func(service, ticket string) error {
		ws, err := openTerminalSocket(srv.URL, service, ticket)
		if err == nil {
			ws.Close()
		}
		return err
	}

	ticket := rig.ticket("s")
	if err := open("s", ticket); err != nil {
		t.Fatalf("a fresh ticket: %v", err)
	}
	if open("s", ticket) == nil {
		t.Error("a ticket opened a second socket")
	}
	if open("other", rig.ticket("s")) == nil {
		t.Error("a ticket opened the terminal of another service")
	}
	if open("s", "&token=live-session") == nil {
		t.Error("the session in the URL opened a terminal")
	}

	// A page of a neighbouring subdomain can make the browser send the cookie, so it is not enough.
	config, _ := websocket.NewConfig("ws"+srv.URL[len("http"):]+"/api/v1/services/s/terminal", "https://other.example.com")
	config.Header.Set("Cookie", sessionCookieName+"=live-session")
	if ws, err := websocket.DialConfig(config); err == nil {
		ws.Close()
		t.Error("the cookie alone opened a terminal")
	}

	late := rig.ticket("s")
	terminalTickets.expire(late)
	if open("s", late) == nil {
		t.Error("an expired ticket opened a terminal")
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/services/s/terminal/ticket", nil)
	req.Header.Set("Authorization", "Bearer member-session")
	w := httptest.NewRecorder()
	rig.router.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("a ticket for a member = %d, want 403", w.Code)
	}

	demoted := rig.ticket("s")
	rig.exec(`UPDATE users SET role = 'member' WHERE id = ?`, admin.ID)
	if open("s", demoted) == nil {
		t.Error("a ticket of a former admin opened a terminal")
	}
}

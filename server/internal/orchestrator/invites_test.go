package orchestrator

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"gettako.dev/tako/internal/store/db"
)

// #665
func TestAnInviteGoesOutByEmail(t *testing.T) {
	r := newFuguRig(t)
	ctx, o := context.Background(), r.orch
	f := newFakeSMTP(t, o)
	r.exec(`INSERT INTO cluster_settings (key, value) VALUES ('user_invites', '[
		{"id":"new","email":"sam@example.com","token":"inv_new","expiresAt":"2999-01-08T06:57:00.000Z"},
		{"id":"old","email":"kim@example.com","token":"inv_old","expiresAt":"2020-01-01T00:00:00.000Z"},
		{"id":"two","email":"a@example.com, b@example.com","token":"inv_two","expiresAt":"2999-01-01T00:00:00.000Z"}]')`)
	send := func(id, console string) error {
		_, err := o.SendInvite(ctx, id, console, db.User{Name: "Dana", Email: "dana@example.com"})
		if err != nil && strings.Contains(err.Error(), "inv_") {
			t.Errorf("the error has the token: %v", err)
		}
		return err
	}

	if err := send("new", "https://tako.example.com"); err == nil || !strings.Contains(err.Error(), "no mail server") {
		t.Errorf("without a mail server: %v", err)
	}
	if err := o.SaveMailServer(ctx, f.server()); err != nil {
		t.Fatal(err)
	}
	f.set(true)
	if err := send("new", "https://tako.example.com"); err == nil || !strings.Contains(err.Error(), "not now") {
		t.Errorf("refused by the mail server: %v", err)
	}
	f.set(false)
	for id, console := range map[string]string{"old": "https://tako.example.com", "two": "https://tako.example.com", "gone": "https://tako.example.com", "new": "javascript:alert(1)"} {
		if _, ok := errors.AsType[ErrInvite](send(id, console)); !ok {
			t.Errorf("%s at %s was not refused", id, console)
		}
	}
	if mails := f.received(); len(mails) != 0 {
		t.Fatalf("sent %+q", mails)
	}

	if err := send("new", "https://tako.example.com/settings"); err != nil {
		t.Fatal(err)
	}
	m := f.received()[0]
	if !slices.Equal(m.to, []string{"sam@example.com"}) || m.subject != "Dana invited you to Tako" {
		t.Errorf("sent %+q", m)
	}
	for _, want := range []string{"Dana (dana@example.com) invited you to the Tako console at tako.example.com.", "\r\nhttps://tako.example.com/invite#token=inv_new\r\n", "until 8 January 2999, 06:57 UTC."} {
		if !strings.Contains(m.body, want) {
			t.Errorf("the email lacks %q:\n%s", want, m.body)
		}
	}
}

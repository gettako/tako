package orchestrator

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http/httptest"
	"net/mail"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type receivedMail struct {
	to            []string
	subject, body string
}

// fakeSMTP is a mail server on 127.0.0.1 that takes the user "tako" with the password "s3cret".
type fakeSMTP struct {
	port  int
	auth  string // the ways to sign in that it offers
	plain bool   // whether it has no STARTTLS

	mu     sync.Mutex
	mails  []receivedMail
	refuse bool
}

func newFakeSMTP(t *testing.T, o *Orchestrator) *fakeSMTP {
	certs := httptest.NewUnstartedServer(nil)
	certs.StartTLS()
	t.Cleanup(certs.Close)
	o.mailRoots = x509.NewCertPool()
	o.mailRoots.AddCert(certs.Certificate())

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	f := &fakeSMTP{port: listener.Addr().(*net.TCPAddr).Port, auth: "PLAIN LOGIN"}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go f.serve(conn, &tls.Config{Certificates: certs.TLS.Certificates})
		}
	}()
	return f
}

func (f *fakeSMTP) serve(conn net.Conn, config *tls.Config) {
	defer func() { conn.Close() }()
	in := bufio.NewReader(conn)
	say := func(line string) { _, _ = io.WriteString(conn, line+"\r\n") }
	read := func() string {
		line, _ := in.ReadString('\n')
		return strings.TrimSpace(line)
	}
	decode := func(text string) string {
		raw, _ := base64.StdEncoding.DecodeString(text)
		return string(raw)
	}
	secure, signedIn := false, false
	var got receivedMail
	signIn := func(ok bool) {
		if signedIn = ok; ok {
			say("235 welcome")
		} else {
			say("535 wrong user or password")
		}
	}
	say("220 fake")
	for {
		line := read()
		f.mu.Lock()
		refuse := f.refuse
		f.mu.Unlock()
		switch verb, rest, _ := strings.Cut(line, " "); verb {
		case "EHLO":
			if secure {
				say("250-fake\r\n250 AUTH " + f.auth)
			} else if f.plain {
				say("250 fake")
			} else {
				say("250-fake\r\n250 STARTTLS")
			}
		case "STARTTLS":
			say("220 go")
			conn = tls.Server(conn, config)
			in, secure = bufio.NewReader(conn), true
		case "AUTH":
			if text, ok := strings.CutPrefix(rest, "PLAIN "); ok {
				signIn(decode(text) == "\x00tako\x00s3cret")
				break
			}
			say("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
			user := decode(read())
			say("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
			signIn(user == "tako" && decode(read()) == "s3cret")
		case "MAIL":
			if refuse || !signedIn {
				say("451 not now")
				break
			}
			got = receivedMail{}
			say("250 ok")
		case "RCPT":
			got.to = append(got.to, strings.TrimSuffix(strings.TrimPrefix(rest, "TO:<"), ">"))
			say("250 ok")
		case "DATA":
			say("354 go")
			var text strings.Builder
			for {
				line, err := in.ReadString('\n')
				if err != nil || line == ".\r\n" {
					break
				}
				text.WriteString(strings.TrimPrefix(line, "."))
			}
			if m, err := mail.ReadMessage(strings.NewReader(text.String())); err == nil {
				got.subject, _ = new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
				body, _ := io.ReadAll(quotedprintable.NewReader(m.Body))
				got.body = string(body)
			}
			f.mu.Lock()
			f.mails = append(f.mails, got)
			f.mu.Unlock()
			say("250 ok")
		case "QUIT":
			say("221 bye")
			return
		default:
			return
		}
	}
}

func (f *fakeSMTP) set(refuse bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refuse = refuse
}

func (f *fakeSMTP) received() []receivedMail {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.mails)
}

func (f *fakeSMTP) server() MailServer {
	return MailServer{Host: "127.0.0.1", Port: f.port, User: "tako", Password: "s3cret", From: "tako@example.com"}
}

const emailTo = `INSERT OR REPLACE INTO cluster_settings (key, value) VALUES ('platform_settings', '{"notificationsEnabled":true,"emailRecipients":"ops@example.com, me@example.com"}')`

// #634
func TestAlertsAndDeploymentsGoOutByEmail(t *testing.T) {
	r := newFuguRig(t)
	ctx, o, all := context.Background(), r.orch, func(string) bool { return true }
	f := newFakeSMTP(t, o)
	r.exec(emailTo)

	// Without a mail server there is no channel, so nothing waits for it.
	if took, missed, err := o.SendAlert(ctx, time.Now(), "Früh", "a = b", all); err != nil || len(took)+len(missed) != 0 {
		t.Fatalf("took %v, missed %v, %v", took, missed, err)
	}
	if err := o.SaveMailServer(ctx, f.server()); err != nil {
		t.Fatal(err)
	}

	f.set(true)
	now := time.Now()
	if _, missed, err := o.SendAlert(ctx, now, "Früh", "a = b", all); err != nil || !slices.Equal(missed, []string{"Email"}) {
		t.Fatalf("missed %v, %v", missed, err)
	}
	if failures, err := o.NotificationFailures(ctx); err != nil || len(failures) != 1 || !strings.Contains(failures[0].Error, "not now") {
		t.Fatalf("failures %+v, %v", failures, err)
	}
	f.set(false)
	if took, _, err := o.SendAlert(ctx, now.Add(2*time.Minute), "Früh", "a = b\n.\nä", all); err != nil || !slices.Equal(took, []string{"Email"}) {
		t.Fatalf("took %v, %v", took, err)
	}

	o.DispatchDeploymentNotification(ctx, DeploymentNotificationData{ServiceName: "web", Status: "failed", Branch: "main", ErrorMsg: "build failed"})
	for range 500 {
		if len(f.received()) == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mails := f.received()
	if len(mails) != 2 {
		t.Fatalf("%d emails, want 2", len(mails))
	}
	to := []string{"ops@example.com", "me@example.com"}
	if m := mails[0]; !slices.Equal(m.to, to) || m.subject != "Früh" || strings.ReplaceAll(m.body, "\r\n", "\n") != "a = b\n.\nä\n" {
		t.Errorf("alert %+q", m)
	}
	if m := mails[1]; !slices.Equal(m.to, to) || m.subject != "Deploy of web failed" || !strings.Contains(m.body, "Branch: main") || !strings.Contains(m.body, "Error: build failed") {
		t.Errorf("deployment %+q", m)
	}
	if err := o.SaveMailServer(ctx, MailServer{}); err != nil {
		t.Fatal(err)
	}
	if took, missed, err := o.SendAlert(ctx, now.Add(time.Hour), "x", "", all); err != nil || len(took)+len(missed) != 0 {
		t.Errorf("turned off, took %v, missed %v, %v", took, missed, err)
	}
}

func TestMailServerThatCannotBeUsed(t *testing.T) {
	r := newFuguRig(t)
	ctx, o := context.Background(), r.orch
	f := newFakeSMTP(t, o)
	send := func(change func(*MailServer)) error {
		t.Helper()
		s := f.server()
		change(&s)
		if err := o.SaveMailServer(ctx, s); err != nil {
			t.Fatal(err)
		}
		return o.SendEmail(ctx, "me@example.com", "s", "b")
	}
	if err := send(func(s *MailServer) { s.Password = "hunter2" }); err == nil || !strings.Contains(err.Error(), "refused the user or password") || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("wrong password: %v", err)
	}
	f.auth = "LOGIN"
	if err := send(func(*MailServer) {}); err != nil {
		t.Errorf("only LOGIN: %v", err)
	}
	f.plain = true
	if err := send(func(*MailServer) {}); err == nil || !strings.Contains(err.Error(), "no encryption") {
		t.Errorf("without TLS: %v", err)
	}
	f.plain = false
	o.mailRoots = nil
	if err := send(func(*MailServer) {}); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("unknown certificate: %v", err)
	}
	if err := o.SendEmail(ctx, "me@example.com, nobody", "s", "b"); err == nil || !strings.Contains(err.Error(), `"nobody" is not an email address`) {
		t.Errorf("wrong recipient: %v", err)
	}
}

func TestMailServerKeepsItsPasswordForItself(t *testing.T) {
	r := newFuguRig(t)
	ctx, o := context.Background(), r.orch
	first := MailServer{Host: "smtp.example.com", Port: 587, User: "tako", Password: "s3cret", From: "tako@example.com"}
	if err := o.SaveMailServer(ctx, first); err != nil {
		t.Fatal(err)
	}
	if raw, _ := o.setting(ctx, mailServerKey); strings.Contains(raw, "s3cret") {
		t.Errorf("stored in the clear: %s", raw)
	}
	edit := first
	edit.Password, edit.From = "", "new@example.com"
	if err := o.SaveMailServer(ctx, edit); err != nil {
		t.Fatal(err)
	}
	if s, err := o.MailServer(ctx); err != nil || s.Password != "s3cret" || s.From != "new@example.com" {
		t.Errorf("%+v, %v", s, err)
	}
	for name, change := range map[string]func(*MailServer){
		"another host":   func(s *MailServer) { s.Host = "evil.example.com" },
		"another port":   func(s *MailServer) { s.Port = 465 },
		"another user":   func(s *MailServer) { s.User = "you" },
		"a URL":          func(s *MailServer) { s.Host = "https://smtp.example.com" },
		"no port":        func(s *MailServer) { s.Port = 0 },
		"a bad sender":   func(s *MailServer) { s.From = "Tako <tako@example.com>" },
		"a local sender": func(s *MailServer) { s.From = "root@localhost" },
	} {
		s := edit
		change(&s)
		if err := o.SaveMailServer(ctx, s); err == nil {
			t.Errorf("%s was saved", name)
		}
	}
}

func TestTakoProSharesTheMailServer(t *testing.T) {
	r := newProRig(t)
	ctx := context.Background()
	sent := func() string {
		r.mu.Lock()
		defer r.mu.Unlock()
		return string(r.ticks[len(r.ticks)-1].Mail)
	}
	r.install()
	if got := sent(); got != "null" {
		t.Fatalf("without a mail server the tick has %q, want null", got)
	}
	if s, err := r.orch.MailServer(ctx); s != nil || err != nil {
		t.Fatalf("a Tako Pro without one gave %+v, %v", s, err)
	}

	// The one that was set there before the update.
	old := MailServer{Host: "smtp.example.com", Port: 465, User: "u", Password: "s3cret", From: "a@example.com"}
	r.mu.Lock()
	r.mail = &old
	r.mu.Unlock()
	r.orch.tickTakoPro(ctx)
	if s, err := r.orch.MailServer(ctx); err != nil || s == nil || *s != old {
		t.Fatalf("took over %+v, %v", s, err)
	}
	if raw, _ := r.orch.setting(ctx, mailServerKey); strings.Contains(raw, "s3cret") {
		t.Errorf("stored in the clear: %s", raw)
	}
	r.orch.tickTakoPro(ctx)
	var back MailServer
	if err := json.Unmarshal([]byte(sent()), &back); err != nil || back != old {
		t.Errorf("it gets %+v, %v", back, err)
	}

	// Turned off here, it stays off.
	if err := r.orch.SaveMailServer(ctx, MailServer{}); err != nil {
		t.Fatal(err)
	}
	r.orch.tickTakoPro(ctx)
	if s, err := r.orch.MailServer(ctx); err != nil || s == nil || s.Host != "" || sent() == "null" {
		t.Errorf("%+v, %v, sent %s", s, err, sent())
	}

	// A password that cannot be read must not replace the good one there.
	r.exec(`UPDATE cluster_settings SET value = '{"host":"smtp.example.com","port":465,"user":"u","password":"enc:v1:AAAA"}' WHERE key = 'mail_server'`)
	r.orch.tickTakoPro(ctx)
	if got := sent(); got != "" {
		t.Errorf("sent %s", got)
	}
}

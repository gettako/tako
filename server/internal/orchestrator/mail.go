package orchestrator

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gettako.dev/tako/internal/security"
	"gettako.dev/tako/internal/store/db"
)

const mailServerKey = "mail_server"

const mailTimeout = 10 * time.Second

// MailServer is where email goes out, for alerts, invites and the status pages of Tako Pro.
type MailServer struct {
	Host     string `json:"host"` // empty when email is turned off
	Port     int    `json:"port"`
	User     string `json:"user"`
	Password string `json:"password"` // encrypted in the database
	From     string `json:"from"`
}

// ErrMailServer is a mistake in the settings of the mail server.
type ErrMailServer string

func (e ErrMailServer) Error() string { return string(e) }

// MailServer returns the mail server with its password, nil when none was ever set. When only the
// password cannot be read, the rest comes with the error.
func (o *Orchestrator) MailServer(ctx context.Context) (*MailServer, error) {
	raw, err := o.setting(ctx, mailServerKey)
	if err != nil || raw == "" {
		return nil, err
	}
	var s MailServer
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return nil, fmt.Errorf("read the mail server: %w", err)
	}
	if s.Password != "" {
		// A snapshot restored with another encryption key.
		if s.Password, err = security.Decrypt(s.Password); err != nil {
			s.Password = ""
			return &s, errors.New("the password of the mail server cannot be read, so enter it again")
		}
	}
	return &s, nil
}

// SaveMailServer stores the mail server. An empty host turns email off, and an empty password keeps
// the stored one.
func (o *Orchestrator) SaveMailServer(ctx context.Context, s MailServer) error {
	s.Host, s.User, s.From = strings.TrimSpace(s.Host), strings.TrimSpace(s.User), strings.TrimSpace(s.From)
	if s.Host == "" {
		s = MailServer{}
	} else {
		if err := s.check(); err != nil {
			return err
		}
		if s.User == "" {
			s.Password = ""
		} else if s.Password == "" {
			before, err := o.MailServer(ctx)
			// The password goes to no other server than the one it was given for.
			if err != nil || before == nil || before.Password == "" || before.Host != s.Host || before.Port != s.Port || before.User != s.User {
				return ErrMailServer("enter the password of the mail server")
			}
			s.Password = before.Password
		}
	}
	value, err := s.seal()
	if err != nil {
		return err
	}
	_, err = o.Queries().SetSetting(ctx, db.SetSettingParams{Key: mailServerKey, Value: value})
	return err
}

func (s MailServer) check() error {
	if strings.ContainsAny(s.Host, " /:@") && net.ParseIP(s.Host) == nil {
		return ErrMailServer("the server must be a host name, such as smtp.example.com")
	}
	if s.Port < 1 || s.Port > 65535 {
		return ErrMailServer("the port must be between 1 and 65535")
	}
	if !isEmailAddress(s.From) {
		return ErrMailServer("the sender must be an email address")
	}
	return nil
}

func (s MailServer) seal() (string, error) {
	if s.Password != "" {
		var err error
		if s.Password, err = security.Encrypt(s.Password); err != nil {
			return "", err
		}
	}
	raw, err := json.Marshal(s)
	return string(raw), err
}

// adoptMailServer keeps the mail server that was set in Tako Pro before Tako had one.
func (o *Orchestrator) adoptMailServer(ctx context.Context, s MailServer) error {
	value, err := s.seal()
	if err != nil {
		return err
	}
	// One saved in the meantime wins.
	res, err := o.db.ExecContext(ctx, "INSERT INTO cluster_settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO NOTHING", mailServerKey, value)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		log.Printf("[orchestrator] took over the mail server of Tako Pro")
	}
	return nil
}

func isEmailAddress(text string) bool {
	a, err := mail.ParseAddress(text)
	if err != nil || a.Address != text || len(text) > 254 {
		return false
	}
	return strings.Contains(text[strings.LastIndex(text, "@"):], ".")
}

// SendEmail sends to a list of addresses separated by commas.
func (o *Orchestrator) SendEmail(ctx context.Context, recipients, subject, body string) error {
	s, err := o.MailServer(ctx)
	if err != nil {
		return err
	}
	if s == nil || s.Host == "" {
		return errors.New("no mail server is set")
	}
	to := emailRecipients(recipients)
	for _, address := range to {
		if !isEmailAddress(address) {
			return fmt.Errorf("%q is not an email address", address)
		}
	}
	return s.send(ctx, o.mailRoots, to, subject, body)
}

// emailIsOn says whether alerts go out by email. A mail server that cannot be read counts, so that the
// failure shows.
func (o *Orchestrator) emailIsOn(ctx context.Context, cfg NotificationSettings) bool {
	if len(emailRecipients(cfg.EmailRecipients)) == 0 {
		return false
	}
	s, err := o.MailServer(ctx)
	return err != nil || s != nil && s.Host != ""
}

func emailRecipients(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(",; \t\r\n", r) })
}

func (s *MailServer) send(ctx context.Context, roots *x509.CertPool, to []string, subject, body string) error {
	ctx, cancel := context.WithTimeout(ctx, mailTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	secure := &tls.Config{ServerName: s.Host, RootCAs: roots}
	if s.Port == 465 {
		conn = tls.Client(conn, secure)
	}
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return err
	}
	_, domain, _ := strings.Cut(s.From, "@")
	if err := c.Hello(domain); err != nil {
		return err
	}
	if s.Port != 465 {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("the mail server offers no encryption on this port")
		}
		if err := c.StartTLS(secure); err != nil {
			return err
		}
	}
	if s.User != "" {
		_, offered := c.Extension("AUTH")
		auth := smtp.PlainAuth("", s.User, s.Password, s.Host)
		if ways := strings.Fields(offered); !slices.Contains(ways, "PLAIN") && slices.Contains(ways, "LOGIN") {
			auth = loginAuth{s.User, s.Password}
		}
		if err := c.Auth(auth); err != nil {
			return fmt.Errorf("the mail server refused the user or password: %w", err)
		}
	}
	if err := c.Mail(s.From); err != nil {
		return err
	}
	for _, address := range to {
		if err := c.Rcpt(address); err != nil {
			return fmt.Errorf("%s: %w", address, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(message(s.From, domain, to, subject, body)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	_ = c.Quit() // the server has taken it already
	return nil
}

func message(from, domain string, to []string, subject, body string) []byte {
	var b bytes.Buffer
	for _, header := range [][2]string{
		{"From", (&mail.Address{Name: "Tako", Address: from}).String()},
		{"To", strings.Join(to, ", ")},
		{"Subject", mime.QEncoding.Encode("utf-8", subject)},
		{"Date", time.Now().Format(time.RFC1123Z)},
		{"Message-ID", "<" + rand.Text() + "@" + domain + ">"},
		{"Auto-Submitted", "auto-generated"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
		{"Content-Transfer-Encoding", "quoted-printable"},
	} {
		b.WriteString(header[0] + ": " + header[1] + "\r\n")
	}
	b.WriteString("\r\n")
	w := quotedprintable.NewWriter(&b)
	_, _ = w.Write([]byte(cmp.Or(body, subject) + "\n"))
	_ = w.Close()
	return b.Bytes()
}

// loginAuth is for servers without PLAIN, such as those of Microsoft. It runs after TLS began.
type loginAuth struct{ user, password string }

func (loginAuth) Start(*smtp.ServerInfo) (string, []byte, error) { return "LOGIN", nil, nil }

func (a loginAuth) Next(challenge []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimSpace(string(challenge))) {
	case "username:", "user name":
		return []byte(a.user), nil
	case "password:":
		return []byte(a.password), nil
	}
	return nil, errors.New("the mail server asks for something unknown")
}

func deploymentEmail(d DeploymentNotificationData) (subject, body string) {
	subject = "Deploy of " + d.ServiceName + " failed"
	if d.Status == "live" {
		subject = d.ServiceName + " is live"
	}
	var lines []string
	add := func(name, value string) {
		if value != "" {
			lines = append(lines, name+": "+value)
		}
	}
	add("Branch", d.Branch)
	add("Commit", d.CommitHash)
	if d.DurationMs > 0 {
		add("Duration", (time.Duration(d.DurationMs) * time.Millisecond).Round(time.Second).String())
	}
	add("URL", d.URL)
	add("Error", d.ErrorMsg)
	return subject, strings.Join(lines, "\n")
}

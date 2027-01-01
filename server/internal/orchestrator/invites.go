package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gettako.dev/tako/internal/store/db"
)

// ErrInvite is why an invite cannot be sent to anyone.
type ErrInvite string

func (e ErrInvite) Error() string { return string(e) }

// SendInvite emails the link of a pending invite to the address it is for, and returns that address.
// The console is its address as the admin opened it, which is also the one in a copied link.
func (o *Orchestrator) SendInvite(ctx context.Context, id, console string, by db.User) (string, error) {
	at, err := url.Parse(console)
	if err != nil || at.Scheme != "http" && at.Scheme != "https" || at.Host == "" {
		return "", ErrInvite("the address of the console must start with http:// or https://")
	}
	raw, err := o.setting(ctx, "user_invites")
	if err != nil {
		return "", err
	}
	type invite struct{ ID, Email, Token, ExpiresAt string }
	var invites []invite
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &invites); err != nil {
			return "", fmt.Errorf("read the invites: %w", err)
		}
	}
	for _, i := range invites {
		if i.ID != id || i.Token == "" {
			continue
		}
		// One address only: the link lets in whoever has it.
		if !isEmailAddress(i.Email) {
			return "", ErrInvite("this invite has no valid email address")
		}
		lines := []string{
			by.Name + " (" + by.Email + ") invited you to the Tako console at " + at.Host + ".",
			"",
			"Open this link to join:",
			at.Scheme + "://" + at.Host + "/invite#token=" + url.QueryEscape(i.Token),
			"",
			"Enter " + i.Email + " as your email address and choose a password.",
		}
		if until, err := time.Parse(time.RFC3339, i.ExpiresAt); err != nil {
			lines = append(lines, "The link works once.")
		} else if time.Now().After(until) {
			return "", ErrInvite("this invite has expired: revoke it and invite them again")
		} else {
			lines = append(lines, "The link works once, until "+until.UTC().Format("2 January 2006, 15:04")+" UTC.")
		}
		return i.Email, o.SendEmail(ctx, i.Email, by.Name+" invited you to Tako", strings.Join(lines, "\n"))
	}
	return "", ErrInvite("this invite was accepted or revoked")
}

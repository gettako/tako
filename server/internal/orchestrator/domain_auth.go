package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gettako.dev/tako/internal/store/db"
)

// DomainAuthUsers returns the "user:bcrypt" entries of a domain, nil when it is open.
func DomainAuthUsers(d db.ServiceDomain) ([]string, error) {
	if d.BasicAuth == "" {
		return nil, nil
	}
	var users []string
	if err := json.Unmarshal([]byte(d.BasicAuth), &users); err != nil || len(users) == 0 {
		return nil, fmt.Errorf("the basic auth credentials of %s are unreadable, set them again", d.Domain)
	}
	return users, nil
}

// DomainAuthUsernames lists who can sign in to a domain.
func DomainAuthUsernames(d db.ServiceDomain) []string {
	users, _ := DomainAuthUsers(d)
	names := make([]string, 0, len(users))
	for _, u := range users {
		name, _, _ := strings.Cut(u, ":")
		names = append(names, name)
	}
	return names
}

// domainAuth builds the host → credentials map the agent applies, nil when no domain is protected.
// The hostnames Tako adds itself fall under "*". They take the primary domain's credentials, and
// when the primary domain is open they are only protected if they would show more than it does.
func domainAuth(doms []db.ServiceDomain, compose bool) (map[string][]string, error) {
	auth := map[string][]string{}
	var first, primary []string
	appIsOpen := false
	for _, d := range doms {
		users, err := DomainAuthUsers(d)
		if err != nil {
			return nil, err
		}
		if users == nil {
			users = []string{}
		}
		auth[strings.TrimSpace(d.Domain)] = users
		if len(users) == 0 {
			if _, isPath := pathRouteOf(d, compose); !isPath {
				appIsOpen = true
			}
			continue
		}
		if first == nil {
			first = users
		}
		if d.IsPrimary != 0 {
			primary = users
		}
	}
	if first == nil {
		return nil, nil
	}
	switch {
	case primary != nil:
		auth["*"] = primary
	case !appIsOpen:
		auth["*"] = first
	}
	return auth, nil
}

// serviceDomainAuth is domainAuth for a node that is about to write the routes. It fails when the
// node's agent would ignore the credentials and leave the domains open.
func (o *Orchestrator) serviceDomainAuth(ctx context.Context, srv db.Service, doms []db.ServiceDomain) (map[string][]string, error) {
	auth, err := domainAuth(doms, strings.TrimSpace(srv.ComposeFile) != "")
	if err != nil || auth == nil {
		return nil, err
	}
	return auth, o.requireDomainAuth(ctx, srv.NodeID)
}

func (o *Orchestrator) requireDomainAuth(ctx context.Context, nodeID string) error {
	return o.requireAgentAction(ctx, nodeID, "domain-auth-probe", "protect domains")
}

// requireAgentAction asks the agent of a node whether it knows what probe stands for.
func (o *Orchestrator) requireAgentAction(ctx context.Context, nodeID, probe, what string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := o.DispatchContainerActionWithResult(ctx, nodeID, "", probe, 10*time.Second)
	if err != nil && strings.HasPrefix(err.Error(), "unsupported action") {
		return fmt.Errorf("the node's agent is too old to %s, update the node first", what)
	}
	return err
}

// SetDomainAuth stores the credentials of a domain and applies them to a running service. When the
// node cannot apply them nothing changes, so a domain never reads as protected while it is open.
func (o *Orchestrator) SetDomainAuth(ctx context.Context, srv db.Service, d db.ServiceDomain, users []string) error {
	value := ""
	if len(users) > 0 {
		if err := o.requireDomainAuth(ctx, srv.NodeID); err != nil {
			return err
		}
		b, _ := json.Marshal(users)
		value = string(b)
	}
	store := func(ctx context.Context, v string) error {
		_, err := o.db.ExecContext(ctx, "UPDATE service_domains SET basic_auth = ? WHERE id = ?", v, d.ID)
		return err
	}
	if err := store(ctx, value); err != nil {
		return err
	}
	if !o.routed(ctx, srv) {
		return nil
	}
	if err := o.SyncServiceRoutes(ctx, srv.ID); err != nil {
		_ = store(context.WithoutCancel(ctx), d.BasicAuth)
		return err
	}
	return nil
}

// routed reports whether a service has routes on its node. A failed deploy leaves the previous
// version serving, so the status alone does not tell.
func (o *Orchestrator) routed(ctx context.Context, srv db.Service) bool {
	return srv.Status == "healthy" || srv.Status == "running" || srv.Status == "maintenance" ||
		(srv.Status != "stopped" && o.HasLiveDeployment(ctx, srv.ID))
}

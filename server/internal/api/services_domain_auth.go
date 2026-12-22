package api

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"
)

// domainAuthCost is below bcrypt's default because Traefik checks the password on every request,
// each image and script of a page included.
const domainAuthCost = 6

const maxDomainAuthUsers = 20

var domainAuthUsername = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,64}$`)

type domainAuthUser struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// hashDomainAuthUsers turns the request into "user:bcrypt" entries. A user without a password keeps
// the one stored in current.
func hashDomainAuthUsers(req []domainAuthUser, current []string) ([]string, error) {
	if len(req) > maxDomainAuthUsers {
		return nil, fmt.Errorf("a domain can have at most %d users", maxDomainAuthUsers)
	}
	stored := map[string]string{}
	for _, entry := range current {
		name, _, _ := strings.Cut(entry, ":")
		stored[name] = entry
	}
	seen := map[string]bool{}
	entries := make([]string, 0, len(req))
	for _, u := range req {
		if !domainAuthUsername.MatchString(u.Username) {
			return nil, fmt.Errorf("invalid username %q: use up to 64 letters, digits, or . _ @ -", u.Username)
		}
		if seen[u.Username] {
			return nil, fmt.Errorf("username %q is listed twice", u.Username)
		}
		seen[u.Username] = true
		if u.Password == "" {
			entry, ok := stored[u.Username]
			if !ok {
				return nil, fmt.Errorf("a password is required for %q", u.Username)
			}
			entries = append(entries, entry)
			continue
		}
		if len(u.Password) < 8 || len(u.Password) > 72 {
			return nil, fmt.Errorf("the password for %q must be 8 to 72 bytes", u.Username)
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(u.Password), domainAuthCost)
		if err != nil {
			return nil, err
		}
		entries = append(entries, u.Username+":"+string(hash))
	}
	return entries, nil
}

// handleSetServiceDomainAuth replaces the users HTTP basic auth lets in to a domain. An empty list
// opens the domain.
func handleSetServiceDomainAuth(orch *orchestrator.Orchestrator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		srv, err := orch.Queries().GetServiceByID(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			RespondError(w, http.StatusNotFound, "service not found")
			return
		}
		var dom *db.ServiceDomain
		domains, _ := orch.Queries().ListServiceDomains(r.Context(), srv.ID)
		for i := range domains {
			// The name works too: editing a service's domains gives them new ids.
			if ref := chi.URLParam(r, "domainId"); domains[i].ID == ref || domains[i].Domain == ref {
				dom = &domains[i]
			}
		}
		if dom == nil {
			RespondError(w, http.StatusNotFound, "domain not found")
			return
		}
		var req struct {
			Users *[]domainAuthUser `json:"users"`
		}
		if err := DecodeJSON(r, &req); err != nil || req.Users == nil {
			RespondError(w, http.StatusBadRequest, "users is required")
			return
		}
		current, _ := orchestrator.DomainAuthUsers(*dom)
		entries, err := hashDomainAuthUsers(*req.Users, current)
		if err != nil {
			RespondError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := orch.SetDomainAuth(r.Context(), srv, *dom, entries); err != nil {
			RespondError(w, http.StatusBadGateway, "Nothing was changed: "+err.Error())
			return
		}

		updated := *dom
		if domains, err = orch.Queries().ListServiceDomains(r.Context(), srv.ID); err == nil {
			for _, d := range domains {
				if d.ID == dom.ID {
					updated = d
				}
			}
		}
		res := newDomainResponse(updated, orch.DomainCertificates(r.Context()))
		_, _ = orch.RecordAudit(r.Context(), orchestrator.AuditLogInput{
			Action:     "update_service_domain_auth",
			TargetType: "service",
			TargetID:   srv.ID,
			TargetName: srv.Name,
			Metadata: map[string]interface{}{
				"domain": dom.Domain,
				"users":  res.AuthUsers,
			},
		})
		RespondJSON(w, http.StatusOK, res)
	}
}

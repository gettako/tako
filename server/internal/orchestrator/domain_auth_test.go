package orchestrator

import (
	"reflect"
	"testing"

	"gettako.dev/tako/internal/store/db"
)

func TestDomainAuth_AutomaticHosts(t *testing.T) {
	a, b := `["ana:x"]`, `["bob:y"]`
	dom := func(name, auth string, primary int64, path string) db.ServiceDomain {
		return db.ServiceDomain{Domain: name, BasicAuth: auth, IsPrimary: primary, Path: path}
	}
	for name, tc := range map[string]struct {
		doms    []db.ServiceDomain
		compose bool
		want    []string
	}{
		"primary protected":                       {[]db.ServiceDomain{dom("a", a, 1, "/"), dom("b", b, 0, "/"), dom("c", "", 0, "/")}, false, []string{"ana:x"}},
		"primary open serves the whole app":       {[]db.ServiceDomain{dom("a", "", 1, "/"), dom("b", b, 0, "/")}, false, nil},
		"primary open serves only a path":         {[]db.ServiceDomain{dom("a", "", 1, "/public"), dom("b", b, 0, "/")}, false, []string{"bob:y"}},
		"compose primary open on another service": {[]db.ServiceDomain{dom("a", "", 1, "/public"), dom("b", b, 0, "/")}, true, nil},
	} {
		got, err := domainAuth(tc.doms, tc.compose)
		if err != nil || !reflect.DeepEqual(got["*"], tc.want) {
			t.Errorf("%s: * = %v, %v; want %v", name, got["*"], err, tc.want)
		}
		if got["b"] == nil || len(got["b"]) != 1 {
			t.Errorf("%s: b lost its credentials: %v", name, got)
		}
	}

	if got, err := domainAuth([]db.ServiceDomain{dom("a", "", 1, "/")}, false); got != nil || err != nil {
		t.Errorf("no protected domain: %v, %v", got, err)
	}
	if _, err := domainAuth([]db.ServiceDomain{dom("a", "garbage", 1, "/")}, false); err == nil {
		t.Error("unreadable credentials must fail instead of opening the domain")
	}
}

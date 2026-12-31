package fugu

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/docker/docker/client"
)

func TestAnAddonIsComparedWithTheRegistry(t *testing.T) {
	const one, two = "sha256:1111111111111111111111111111111111111111111111111111111111111111", "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	latest, registry, pulls, others := one, true, 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.Path; {
		case strings.HasSuffix(path, "/containers/tako-fugu/json"):
			_, _ = w.Write([]byte(`{"Id":"c","Image":"sha256:running"}`))
		case strings.HasSuffix(path, "/images/sha256:running/json"):
			_, _ = w.Write([]byte(`{"Id":"sha256:running","RepoDigests":["ghcr.io/gettako/fugu@` + one + `"],"Config":{"Labels":{"org.opencontainers.image.revision":"abc"}}}`))
		case strings.HasSuffix(path, "/distribution/ghcr.io/gettako/fugu:nightly/json") && registry:
			_, _ = w.Write([]byte(`{"Descriptor":{"digest":"` + latest + `"}}`))
		case strings.HasSuffix(path, "/images/create"):
			pulls++
			if !registry {
				_, _ = w.Write([]byte(`{"error":"no such host"}`))
			}
		case strings.HasSuffix(path, "/json"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"not here"}`))
		default:
			others++
		}
	}))
	t.Cleanup(srv.Close)
	cli, err := client.NewClientWithOpts(client.WithHost("tcp://"+srv.Listener.Addr().String()), client.WithVersion("1.47"))
	if err != nil {
		t.Fatal(err)
	}
	m := New(cli, nil, t.TempDir(), t.TempDir())
	ask := func(container, more string) (string, error) {
		return m.HandleAddon(t.Context(), `{"container":"`+container+`","image":"ghcr.io/gettako/fugu:nightly"`+more+`}`)
	}

	if got, err := ask("tako-fugu", ""); err != nil || got != `{"build":"abc","newest":true}` {
		t.Errorf("%s %v", got, err)
	}
	latest = two
	if got, err := ask("tako-fugu", ""); err != nil || got != `{"build":"abc","newest":false}` {
		t.Errorf("%s %v", got, err)
	}
	if _, err := ask("tako-pro", ""); err == nil || !strings.Contains(err.Error(), "does not run on this node") {
		t.Errorf("%v", err)
	}
	if _, err := ask("web", `,"download":true`); err == nil || pulls != 0 {
		t.Errorf("a container of the operator: %v", err)
	}
	if got, err := ask("tako-fugu", `,"download":true`); err != nil || got != "" || pulls != 1 {
		t.Errorf("%q %v, %d downloads", got, err, pulls)
	}
	registry = false
	if got, err := ask("tako-fugu", ""); err == nil {
		t.Errorf("without the registry: %s", got)
	}
	if _, err := ask("tako-fugu", `,"download":true`); err == nil || !strings.Contains(err.Error(), "no such host") {
		t.Errorf("%v", err)
	}
	if others != 0 {
		t.Errorf("%d other requests to Docker, such as one that stops a container", others)
	}
}

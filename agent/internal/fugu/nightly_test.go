package fugu

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/agent/internal/buildinfo"
	"github.com/docker/docker/client"
)

func TestIsNightly(t *testing.T) {
	for ref, want := range map[string]bool{
		"ghcr.io/gettako/fugu:nightly": true, "ghcr.io/gettako/fugu:0.2.0": false,
		"tako-fugu:nightly": false, "ghcr.io/gettako/fugu:nightly@sha256:abc": false,
	} {
		if isNightly(ref) != want {
			t.Errorf("%s: %v", ref, !want)
		}
	}
}

// fakeDocker counts the downloads. newest is the image that the next one brings.
type fakeDocker struct {
	pulls, touched int
	here, newest   string
	fails          bool
}

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch path := r.URL.Path; {
	case strings.HasSuffix(path, "/_ping"):
	case strings.HasSuffix(path, "/images/create"):
		f.pulls++
		if f.fails {
			_, _ = w.Write([]byte(`{"error":"no such host"}`))
			return
		}
		f.here = f.newest
	case strings.Contains(path, "/images/") && f.here != "":
		_, _ = fmt.Fprintf(w, `{"Id":%q}`, f.here)
	default:
		if strings.Contains(path, "/containers/") {
			f.touched++
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"not here"}`))
	}
}

func newNightlyRig(t *testing.T) (*Manager, *fakeDocker) {
	t.Helper()
	docker := &fakeDocker{here: "sha256:one", newest: "sha256:one"}
	srv := httptest.NewServer(docker)
	t.Cleanup(srv.Close)
	cli, err := client.NewClientWithOpts(client.WithHost("tcp://"+srv.Listener.Addr().String()), client.WithVersion("1.47"))
	if err != nil {
		t.Fatal(err)
	}
	was := buildinfo.Commit
	t.Cleanup(func() { buildinfo.Commit = was })
	return New(cli, nil, t.TempDir(), t.TempDir()), docker
}

func asked(t *testing.T, m *Manager, image string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(m.stateDir, "request.json"), []byte(`{"image":"`+image+`","engineImage":"engine:1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestANightlyIsDownloadedOncePerUpdateOfTako(t *testing.T) {
	m, docker := newNightlyRig(t)
	update := func(tako string) error {
		buildinfo.Commit, m.updateTried = tako, time.Time{}
		return m.Update(t.Context())
	}
	if err := update("one"); err != nil || docker.pulls != 0 {
		t.Errorf("without Fugu: %v, %d downloads", err, docker.pulls)
	}
	asked(t, m, "ghcr.io/gettako/fugu:0.2.0")
	if err := update("one"); err != nil || docker.pulls != 0 {
		t.Errorf("a release: %v, %d downloads", err, docker.pulls)
	}

	asked(t, m, "ghcr.io/gettako/fugu:nightly")
	for _, step := range []struct {
		tako  string
		pulls int
	}{{"one", 1}, {"one", 1}, {"two", 2}} {
		if err := update(step.tako); err != nil || docker.pulls != step.pulls {
			t.Errorf("%+v: %v, %d downloads", step, err, docker.pulls)
		}
	}
	if docker.touched != 0 {
		t.Error("the same image touched the containers")
	}

	docker.newest = "sha256:two"
	if err := update("three"); err == nil || docker.touched == 0 {
		t.Errorf("a new image was not applied: %v", err) // this Docker cannot run it
	}
}

func TestAFailedDownloadIsTriedAgainLater(t *testing.T) {
	m, docker := newNightlyRig(t)
	asked(t, m, "ghcr.io/gettako/fugu:nightly")
	docker.fails = true
	if err := m.Update(t.Context()); err == nil || !strings.Contains(err.Error(), "no such host") {
		t.Errorf("%v", err)
	}
	if err := m.Update(t.Context()); err != nil || docker.pulls != 1 || docker.touched != 0 {
		t.Errorf("at once again: %v, %d downloads, %d", err, docker.pulls, docker.touched)
	}
	docker.fails, m.updateTried = false, time.Now().Add(-2*time.Hour)
	if err := m.Update(t.Context()); err != nil || docker.pulls != 2 {
		t.Errorf("an hour later: %v, %d downloads", err, docker.pulls)
	}
}

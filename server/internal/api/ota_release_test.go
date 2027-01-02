package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/buildinfo"
)

const (
	releaseCommit = "cccccccccccccccccccccccccccccccccccccccc"
	olderCommit   = "dddddddddddddddddddddddddddddddddddddddd"
)

// githubReleases serves the two GitHub endpoints a stable cluster reads: the releases listing
// (newest first, pre-releases included) and the commit a tag points at.
func githubReleases(t *testing.T, listing string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/gettako/tako/releases":
			if r.URL.Query().Get("per_page") != "1" {
				t.Errorf("the listing must ask for one release, got %q", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(listing))
		case "/repos/gettako/tako/commits/v0.3.1":
			_, _ = w.Write([]byte(releaseCommit + "\n"))
		case "/repos/gettako/tako/tags":
			_, _ = w.Write([]byte(tagListing))
		default:
			http.NotFound(w, r)
		}
	}))
	old := githubAPI
	githubAPI = srv.URL
	t.Cleanup(func() { githubAPI = old; srv.Close() })
}

// The release candidates of v0.3.1 and v0.3.0 are on the commit of their release, on either side of it.
const tagListing = `[
	{"name":"v0.3.1","commit":{"sha":"` + releaseCommit + `"}},
	{"name":"v0.3.1-rc.2","commit":{"sha":"` + releaseCommit + `"}},
	{"name":"v0.3.0-rc.1","commit":{"sha":"` + olderCommit + `"}},
	{"name":"v0.3.0","commit":{"sha":"` + olderCommit + `"}}
]`

const prereleaseListing = `[{"tag_name":"v0.3.1","html_url":"https://example.test/r","body":"notes","prerelease":true}]`

func TestLatestReleaseSeesPreReleases(t *testing.T) {
	githubReleases(t, prereleaseListing)
	tag, url, body, err := fetchLatestGitHubRelease(context.Background())
	if err != nil || tag != "v0.3.1" || url != "https://example.test/r" || body != "notes" {
		t.Fatalf("got %q %q %q %v", tag, url, body, err)
	}
	if tag, commit := latestReleaseTarget(context.Background()); tag != "v0.3.1" || commit != releaseCommit {
		t.Fatalf("target = %q %q", tag, commit)
	}
}

func TestLatestReleaseTargetWithoutReleases(t *testing.T) {
	githubReleases(t, `[]`)
	if tag, commit := latestReleaseTarget(context.Background()); tag != "" || commit != "" {
		t.Fatalf("an empty listing gave %q %q", tag, commit)
	}
}

func TestStableVersionCheckComparesTheReleaseCommit(t *testing.T) {
	githubReleases(t, prereleaseListing)
	oldChannel, oldCommit := buildinfo.Channel, buildinfo.Commit
	t.Cleanup(func() {
		buildinfo.Channel, buildinfo.Commit = oldChannel, oldCommit
		buildinfo.SetReleases(nil)
	})
	buildinfo.Channel = "stable"

	for name, c := range map[string]struct{ commit, want, current string }{
		"running the release":    {releaseCommit, updateUpToDate, "v0.3.1"},
		"running an older one":   {olderCommit, updateAvailable, "v0.3.0"},
		"a build with no commit": {"", updateUnknown, "stable+unknown"},
	} {
		buildinfo.Commit = c.commit
		versionCacheMu.Lock()
		cachedVersionInfo = nil
		versionCacheMu.Unlock()
		got := getOrCheckSystemVersion(context.Background())
		if got.UpdateStatus != c.want || got.LatestVersion != "v0.3.1" || got.UpdateAvailable != (c.want == updateAvailable) {
			t.Errorf("%s: status %q latest %q available %v, want %q", name, got.UpdateStatus, got.LatestVersion, got.UpdateAvailable, c.want)
		}
		if got.CurrentVersion != c.current || got.Commit != c.commit {
			t.Errorf("%s: runs %q at %q, want %q", name, got.CurrentVersion, got.Commit, c.current)
		}
	}
	versionCacheMu.Lock()
	cachedVersionInfo = nil
	versionCacheMu.Unlock()
}

func TestStableRunSendsTheTagWithTheCommit(t *testing.T) {
	h := newHost()
	h.onUpdate = func(h *fakeHost, id string) { h.setCommit(id, otaTarget) }
	c := newOTACoordinator(h, "")
	c.poll, c.nodeWindow = time.Millisecond, 150*time.Millisecond
	run, err := c.StartRelease(context.Background(), "v0.3.1", otaTarget, "snap", "aaaaaaa1", []string{"w1"})
	if err != nil {
		t.Fatal(err)
	}
	if run.Tag != "v0.3.1" {
		t.Fatalf("run tag = %q", run.Tag)
	}
	done := waitRun(t, c)
	if done.State != "succeeded" {
		t.Fatalf("run %+v", done)
	}
	if done.Message != "every node is on v0.3.1" || done.Nodes[0].Message != "now on v0.3.1" {
		t.Errorf("the run does not name the release: %q, %q", done.Message, done.Nodes[0].Message)
	}
	if len(h.targets) != 1 || h.targets[0] != "v0.3.1@"+otaTarget {
		t.Fatalf("a stable node is told the tag and the commit, got %v", h.targets)
	}
}

func TestNightlyRunSendsOnlyTheCommit(t *testing.T) {
	h := newHost()
	h.onUpdate = func(h *fakeHost, id string) { h.setCommit(id, otaTarget) }
	runOTA(t, h, "", "w1")
	if len(h.targets) != 1 || strings.Contains(h.targets[0], "@") || h.targets[0] != otaTarget {
		t.Fatalf("a nightly node is told the commit alone, got %v", h.targets)
	}
}

package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCompareWithMain(t *testing.T) {
	cases := []struct {
		name       string
		commit     string
		code       int
		body       string
		wantStatus string
		wantBehind int
		wantLatest string
	}{
		{"main is ahead", "abc1234", 200, `{"status":"ahead","ahead_by":300,"html_url":"u","commits":[{"sha":"c1","commit":{"message":"fix: picker\n\nbody"}},{"sha":"c2","commit":{"message":"feat: ota"}}]}`, updateAvailable, 300, "mainhead123"},
		{"identical", "abc1234", 200, `{"status":"identical","ahead_by":0}`, updateUpToDate, 0, ""},
		{"build is ahead of main", "abc1234", 200, `{"status":"behind"}`, updateUpToDate, 0, ""},
		{"diverged", "abc1234", 200, `{"status":"diverged"}`, updateUnknown, 0, ""},
		{"commit not on GitHub", "abc1234", 404, `{"message":"Not Found"}`, updateUnknown, 0, ""},
		{"rate limited", "abc1234", 403, `{}`, updateUnknown, 0, ""},
		{"garbage", "abc1234", 200, `not json`, updateUnknown, 0, ""},
		{"build without a commit", "", 200, `{"status":"identical"}`, updateUnknown, 0, ""},
	}
	for _, c := range cases {
		var gotPath string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/repos/gettako/tako/actions/workflows/nightly.yml/runs" {
				w.WriteHeader(404) // no images so far
				return
			}
			if r.URL.Path == "/repos/gettako/tako/commits/main" {
				_, _ = w.Write([]byte("mainhead123\n"))
				return
			}
			gotPath = r.URL.Path
			w.WriteHeader(c.code)
			_, _ = w.Write([]byte(c.body))
		}))
		old := githubAPI
		githubAPI = srv.URL
		got := compareWithMain(context.Background(), c.commit)
		githubAPI = old
		srv.Close()

		if got.Status != c.wantStatus || got.CommitsBehind != c.wantBehind || got.LatestCommit != c.wantLatest {
			t.Errorf("%s: got %+v, want status %s behind %d latest %q", c.name, got, c.wantStatus, c.wantBehind, c.wantLatest)
		}
		if c.wantStatus == updateAvailable && (len(got.Commits) != 2 || got.Commits[0].Title != "fix: picker" || got.Commits[1].SHA != "c2") {
			t.Errorf("%s: incoming commits not read: %+v", c.name, got.Commits)
		}
		if c.commit != "" && gotPath != "/repos/gettako/tako/compare/"+c.commit+"...mainhead123" {
			t.Errorf("%s: unexpected request path %q", c.name, gotPath)
		}
	}
}

// A commit without images, such as one of the docs, is no update.
func TestNightlyIsTheNewestCommitWithImages(t *testing.T) {
	const built = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	runs, relation := `{"workflow_runs":[{"head_sha":"`+built+`"}]}`, "ahead"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/gettako/tako/actions/workflows/nightly.yml/runs":
			if q := r.URL.Query(); q.Get("branch") != "main" || q.Get("status") != "success" {
				t.Errorf("asked for %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(runs))
		case "/repos/gettako/tako/commits/main":
			_, _ = w.Write([]byte("mainhead123\n"))
		case "/repos/gettako/tako/compare/abc1234..." + built, "/repos/gettako/tako/compare/abc1234...mainhead123":
			_, _ = w.Write([]byte(`{"status":"` + relation + `","ahead_by":2}`))
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	}))
	old := githubAPI
	githubAPI = srv.URL
	t.Cleanup(func() { githubAPI = old; srv.Close() })

	ctx := context.Background()
	if got := compareWithMain(ctx, "abc1234"); got.LatestCommit != built {
		t.Errorf("%+v", got)
	}
	if got := nightlyTarget(ctx, "abc1234"); got != built {
		t.Errorf("target %q", got)
	}
	// Nodes that lag behind get the build of the master, never an older one.
	relation = "behind"
	if got := nightlyTarget(ctx, "abc1234"); got != "abc1234" {
		t.Errorf("target %q for a master that is newer", got)
	}
	relation = "ahead"
	for _, odd := range []string{`{"workflow_runs":[]}`, `{"workflow_runs":[{"head_sha":"x; rm"}]}`, `no`} {
		runs = odd
		if got := nightlyTarget(ctx, "abc1234"); got != "mainhead123" {
			t.Errorf("%s: target %q", odd, got)
		}
	}
}

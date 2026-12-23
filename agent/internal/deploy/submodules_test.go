package deploy

import (
	"archive/tar"
	"context"
	"io"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitServer serves the bare repositories under a directory. Paths that start with /private or
// /other-private need the token.
func gitServer(t *testing.T) (dir, url string) {
	t.Helper()
	execPath, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		t.Skip("git not installed")
	}
	dir = t.TempDir()
	backend := &cgi.Handler{
		Path: filepath.Join(strings.TrimSpace(string(execPath)), "git-http-backend"),
		Env:  []string{"GIT_PROJECT_ROOT=" + dir, "GIT_HTTP_EXPORT_ALL=1"},
	}
	if _, err := os.Stat(backend.Path); err != nil {
		t.Skip("git-http-backend not installed")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pass, _ := r.BasicAuth(); strings.Contains(r.URL.Path, "private") && pass != "s3cret" {
			w.Header().Set("WWW-Authenticate", "Basic")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return dir, srv.URL
}

// addRepo publishes a repository with one file and the given submodules, path to URL.
func addRepo(t *testing.T, root, name, file string, submodules map[string]string) (work, commit string) {
	t.Helper()
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	work = t.TempDir()
	gitIn(t, work, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(work, file), []byte(name), 0o644); err != nil {
		t.Fatal(err)
	}
	var modules strings.Builder
	for path, target := range submodules {
		url, sha, _ := strings.Cut(target, "#")
		modules.WriteString("[submodule \"" + path + "\"]\n\tpath = " + path + "\n\turl = " + url + "\n")
		gitIn(t, work, "update-index", "--add", "--cacheinfo", "160000,"+sha+","+path)
	}
	if modules.Len() > 0 {
		if err := os.WriteFile(filepath.Join(work, ".gitmodules"), []byte(modules.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, work, "add", ".gitmodules")
	}
	gitIn(t, work, "add", file)
	gitIn(t, work, "commit", "-q", "-m", name)
	gitIn(t, work, "clone", "-q", "--bare", work, filepath.Join(root, name+".git"))
	gitIn(t, work, "remote", "add", "origin", filepath.Join(root, name+".git"))
	return work, gitIn(t, work, "rev-parse", "HEAD")
}

func clone(t *testing.T, url, commit string) (dir, logs string, err error) {
	t.Helper()
	dir = t.TempDir()
	var b strings.Builder
	_, err = cloneRepo(context.Background(), url, "main", commit, dir, func(step, msg string, _ bool) { b.WriteString(step + ": " + msg + "\n") })
	return dir, b.String(), err
}

// #381: the directory of a submodule was there, but empty.
func TestCloneFetchesSubmodules(t *testing.T) {
	root, url := gitServer(t)
	_, inner := addRepo(t, root, "inner", "inner.txt", nil)
	lib, pinned := addRepo(t, root, "team/lib", "lib.txt", map[string]string{"nested": url + "/inner.git#" + inner})
	// The branch moves on; the repository keeps using the commit it names.
	gitIn(t, lib, "commit", "-q", "--allow-empty", "-m", "later")
	gitIn(t, lib, "push", "-q", "origin", "main")
	app, first := addRepo(t, root, "team/app", "app.txt", map[string]string{"sub/lib": "../lib.git#" + pinned})
	gitIn(t, app, "rm", "-q", "--cached", "sub/lib")
	gitIn(t, app, "commit", "-q", "-m", "without the submodule")
	gitIn(t, app, "push", "-q", "origin", "main")

	dir, logs, err := clone(t, url+"/team/app.git", first)
	if err != nil {
		t.Fatalf("clone: %v\n%s", err, logs)
	}
	for path, want := range map[string]string{"sub/lib/lib.txt": "team/lib", "sub/lib/nested/inner.txt": "inner"} {
		if got, err := os.ReadFile(filepath.Join(dir, path)); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v", path, got, err)
		}
	}
	if got := gitIn(t, filepath.Join(dir, "sub/lib"), "rev-parse", "HEAD"); got != pinned {
		t.Errorf("submodule at %s, want %s", got, pinned)
	}

	// A .git file in the build context makes tools in the build look for a repository that is not there.
	stream, err := createTarArchive(dir)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for tr := tar.NewReader(stream); ; {
		h, err := tr.Next()
		if err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		found = found || h.Name == "sub/lib/nested/inner.txt"
		if filepath.Base(h.Name) == ".git" {
			t.Errorf("%s is in the build context", h.Name)
		}
	}
	if !found {
		t.Error("the submodule is not in the build context")
	}
}

func TestPrivateSubmodules(t *testing.T) {
	root, url := gitServer(t)
	_, lib := addRepo(t, root, "private/lib", "lib.txt", nil)
	_, other := addRepo(t, root, "other-private/lib", "lib.txt", nil)
	addRepo(t, root, "private/app", "app.txt", map[string]string{"lib": url + "/private/lib.git#" + lib})
	host := strings.TrimPrefix(url, "http://")
	addRepo(t, root, "private/ssh", "app.txt", map[string]string{"lib": "ssh://git@" + strings.Split(host, ":")[0] + "/private/lib.git#" + lib})
	addRepo(t, root, "private/foreign", "app.txt", map[string]string{"lib": url + "/other-private/lib.git#" + other})
	withToken := strings.Replace(url, "http://", "http://x-access-token:s3cret@", 1)

	dir, logs, err := clone(t, withToken+"/private/app.git", "")
	if err != nil {
		t.Fatalf("a submodule of the same owner: %v\n%s", err, logs)
	}
	if _, err := os.Stat(filepath.Join(dir, "lib", "lib.txt")); err != nil {
		t.Error(err)
	}

	// The agent has no SSH key, and most submodules are added with their SSH address.
	if dir, logs, err = clone(t, withToken+"/private/ssh.git", ""); err != nil {
		t.Fatalf("a submodule with an SSH address: %v\n%s", err, logs)
	}
	if _, err := os.Stat(filepath.Join(dir, "lib", "lib.txt")); err != nil {
		t.Error(err)
	}

	// The token is for one owner and is not sent to another.
	_, logs, err = clone(t, withToken+"/private/foreign.git", "")
	if err == nil {
		t.Fatal("a submodule that cannot be read did not fail the clone")
	}
	for _, text := range []string{err.Error(), logs} {
		if !strings.Contains(text, "other-private/lib.git") || !strings.Contains(text, "submodule") || !strings.Contains(text, "private submodule") {
			t.Errorf("the reason is missing: %s", text)
		}
		if strings.Contains(text, "s3cret") {
			t.Errorf("the token is in the message: %s", text)
		}
	}
}

func TestComposeCheckoutUpdatesSubmodules(t *testing.T) {
	root, url := gitServer(t)
	lib, one := addRepo(t, root, "team/lib", "lib.txt", nil)
	app, _ := addRepo(t, root, "team/app", "app.txt", map[string]string{"lib": url + "/team/lib.git#" + one})
	dir := filepath.Join(t.TempDir(), "src")
	sync := func() {
		t.Helper()
		if _, err := syncComposeRepo(context.Background(), url+"/team/app.git", "main", "", dir, func(string, string, bool) {}); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	gitIn(t, lib, "commit", "-q", "--allow-empty", "-m", "two")
	two := gitIn(t, lib, "rev-parse", "HEAD")
	gitIn(t, lib, "push", "-q", "origin", "main")
	gitIn(t, app, "update-index", "--cacheinfo", "160000,"+two+",lib")
	gitIn(t, app, "commit", "-q", "-m", "use two")
	gitIn(t, app, "push", "-q", "origin", "main")
	sync()
	if got := gitIn(t, filepath.Join(dir, "lib"), "rev-parse", "HEAD"); got != two {
		t.Errorf("submodule at %s after the update, want %s", got, two)
	}
}

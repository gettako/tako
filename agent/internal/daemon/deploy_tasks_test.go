package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gettako.dev/tako/agent/internal/deploy"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// taskStream records what the agent sends to the master.
type taskStream struct {
	takov1.AgentService_StreamTasksClient
	mu   sync.Mutex
	sent []*takov1.AgentTaskResult
}

func (s *taskStream) Send(r *takov1.AgentTaskResult) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, r)
	return nil
}

func runAction(t *testing.T, d *Daemon, target, action string) *takov1.ContainerActionResponse {
	t.Helper()
	s := &taskStream{}
	d.handleTask(context.Background(), s, &takov1.MasterTask{TaskId: "t", Task: &takov1.MasterTask_ContainerAction{
		ContainerAction: &takov1.ContainerActionRequest{ContainerId: target, Action: action},
	}})
	if len(s.sent) != 1 || s.sent[0].GetContainerActionResult() == nil {
		t.Fatalf("expected one action result, got %v", s.sent)
	}
	return s.sent[0].GetContainerActionResult()
}

func traefikFilesAction(t *testing.T, req map[string]string) string {
	t.Helper()
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return "traefik-files:" + string(raw)
}

// Regression test for #255: the master could not reach the Traefik files of another node.
func TestTraefikFilesAction(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "dynamic")
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", dir)
	d := &Daemon{executor: deploy.NewExecutor(nil)}
	do := func(op, name, content string) (files []string, missing, ok bool, msg string) {
		res := runAction(t, d, "", traefikFilesAction(t, map[string]string{"op": op, "name": name, "content": content}))
		var out struct {
			Files []struct {
				Name, UpdatedAt, Content string
				Size                     int64
			}
			Missing bool
		}
		if res.Success {
			if err := json.Unmarshal([]byte(res.Message), &out); err != nil || out.Files == nil {
				t.Fatalf("%s: %v in %s", op, err, res.Message)
			}
		}
		for _, f := range out.Files {
			if f.UpdatedAt == "" || (op != "list" && f.Size != int64(len(f.Content))) {
				t.Fatalf("incomplete file: %+v", f)
			}
			files = append(files, f.Name+"="+f.Content)
		}
		return files, out.Missing, res.Success, res.Message
	}

	if files, _, ok, msg := do("list", "", ""); !ok || len(files) != 0 {
		t.Fatalf("list without a directory: %v %s", files, msg)
	}
	if files, _, ok, msg := do("write", "web.yml", "http: {}\n"); !ok || len(files) != 1 || files[0] != "web.yml=http: {}\n" {
		t.Fatalf("write: %v %s", files, msg)
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "web.yml")); err != nil || string(raw) != "http: {}\n" {
		t.Fatalf("on disk: %q %v", raw, err)
	}
	if files, _, _, _ := do("read", "web.yml", ""); len(files) != 1 || files[0] != "web.yml=http: {}\n" {
		t.Fatalf("read: %v", files)
	}

	// Files that are not Traefik's, and links out of the directory, stay out of reach.
	secret := filepath.Join(root, "secret.yml")
	for path, content := range map[string]string{secret: "secret", filepath.Join(dir, "acme.json"): "{}", filepath.Join(dir, "web.yml.tmp"): "x"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(secret, filepath.Join(dir, "link.yml")); err != nil {
		t.Fatal(err)
	}
	if files, _, _, _ := do("list", "", ""); len(files) != 1 || files[0] != "web.yml=" {
		t.Fatalf("list: %v", files)
	}
	if _, missing, _, _ := do("read", "link.yml", ""); !missing {
		t.Fatal("a link out of the directory was read")
	}
	for _, name := range []string{"", "../secret.yml", "..", "/etc/passwd", "a/b.yml", `a\b.yml`, "acme.json", "web.toml", ".yml", "a..yml", "traefik.yml", strings.Repeat("a", 80) + ".yml"} {
		for _, op := range []string{"write", "delete", "read"} {
			if _, _, ok, _ := do(op, name, "x"); ok {
				t.Fatalf("%s of %q was accepted", op, name)
			}
		}
	}
	if raw, err := os.ReadFile(secret); err != nil || string(raw) != "secret" {
		t.Fatalf("a file outside the directory changed: %q %v", raw, err)
	}

	if _, missing, ok, msg := do("delete", "web.yml", ""); !ok || missing {
		t.Fatalf("delete: %s", msg)
	}
	if _, missing, _, _ := do("delete", "web.yml", ""); !missing {
		t.Fatal("deleting a missing file reported success")
	}
	if _, _, ok, _ := do("format", "web.yml", ""); ok {
		t.Fatal("an unknown operation was accepted")
	}

	// A failed write is reported.
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", secret)
	if _, _, ok, msg := do("write", "web.yml", "x"); ok || msg == "" {
		t.Fatalf("a failed write reported success: %s", msg)
	}
}

// Regression test for #253: removing a service right after cancelling its deploy ran alongside it, so
// the deploy could bring the containers back.
func TestRemoveWaitsForTheRunningDeploy(t *testing.T) {
	t.Setenv("TAKO_COMPOSE_DIR", t.TempDir())
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	d := &Daemon{executor: deploy.NewExecutor(nil)}
	unlock, err := d.executor.LockService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		runAction(t, d, "tako-app-web", "remove")
	}()
	select {
	case <-done:
		t.Fatal("the service was removed while its deploy was still running")
	case <-time.After(100 * time.Millisecond):
	}
	unlock()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the removal did not continue after the deploy")
	}
}

// runDeploy runs a deploy task and returns the errors it reported.
func runDeploy(d *Daemon) []string {
	s := &taskStream{}
	d.handleTask(context.Background(), s, &takov1.MasterTask{TaskId: "t", Task: &takov1.MasterTask_Deploy{
		Deploy: &takov1.DeployRequest{DeploymentId: "dep-1", ServiceName: "web", Image: "web:1"},
	}})
	var errs []string
	for _, r := range s.sent {
		if c := r.GetDeployLog(); c.GetIsError() {
			errs = append(errs, c.GetMessage())
		}
	}
	return errs
}

// Regression test for #253: a cancelled deploy ended in silence, so the master could not tell when it
// had really stopped.
func TestCancelledDeployReportsItsEndOnce(t *testing.T) {
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	d := &Daemon{executor: deploy.NewExecutor(nil)}
	unlock, err := d.executor.LockService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	go func() {
		for len(d.activeDeploymentIDs()) == 0 {
			time.Sleep(time.Millisecond)
		}
		runAction(t, d, "dep-1", "cancel-deploy")
	}()
	if got := runDeploy(d); len(got) != 1 || !strings.Contains(got[0], "it was cancelled") {
		t.Fatalf("errors = %q", got)
	}
}

// Regression test for #253: when the master's cancel never arrives, the deploy must still end, and
// say so.
func TestDeployStopsAtItsTimeLimit(t *testing.T) {
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	defer func(old time.Duration) { deployTimeout = old }(deployTimeout)
	deployTimeout = 50 * time.Millisecond

	d := &Daemon{executor: deploy.NewExecutor(nil)}
	unlock, err := d.executor.LockService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if got := runDeploy(d); len(got) != 1 || !strings.Contains(got[0], "did not finish within 50ms") {
		t.Fatalf("errors = %q", got)
	}
	if ids := d.activeDeploymentIDs(); len(ids) != 0 {
		t.Fatalf("still active: %v", ids)
	}
}

// Regression test for #243: the agent has to remember which deployment a stack runs, also after its
// own container is replaced, and must not claim one that failed.
func TestComposeDeploymentIsRememberedOnlyWhenItSucceeded(t *testing.T) {
	bin := t.TempDir()
	docker := "#!/bin/sh\ncase \"$*\" in *up*) exit \"${FAKE_UP_EXIT:-0}\";; esac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(docker), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("TAKO_COMPOSE_DIR", t.TempDir())
	t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
	state := filepath.Join(t.TempDir(), "agent.json")
	run := func(depID string) {
		d := &Daemon{cfg: Config{StateFile: state}, executor: deploy.NewExecutor(nil)}
		d.handleTask(context.Background(), &taskStream{}, &takov1.MasterTask{TaskId: depID, Task: &takov1.MasterTask_Deploy{
			Deploy: &takov1.DeployRequest{DeploymentId: depID, ServiceName: "stack", EnvVars: map[string]string{
				"_TAKO_COMPOSE_FILE": "services:\n  web:\n    image: web\n",
			}},
		}})
	}
	restarted := &Daemon{cfg: Config{StateFile: state}}
	run("dep-1")
	if got := restarted.composeDeployment("tako-app-stack"); got != "dep-1" {
		t.Fatalf("recorded %q, want dep-1", got)
	}
	t.Setenv("FAKE_UP_EXIT", "1")
	run("dep-2")
	if got := restarted.composeDeployment("tako-app-stack"); got != "dep-1" {
		t.Fatalf("recorded %q after a failed deployment, want dep-1", got)
	}
}

// Regression test for #253: a stack cancelled during its health check stayed up, and the master was not
// told, so nobody removed it or brought the previous one back.
func TestCancelledStackSaysThatItsContainersRun(t *testing.T) {
	for line, want := range map[string]bool{"Container tako-app-stack-web-1  Started": true, "Image web Pulling": false} {
		bin, ready := t.TempDir(), filepath.Join(t.TempDir(), "ready")
		script := "#!/bin/sh\ncase \"$*\" in *up*) echo '" + line + "'; touch " + ready + "; sleep 1;; esac\nexit 0\n"
		if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+":/usr/bin:/bin")
		t.Setenv("TAKO_COMPOSE_DIR", t.TempDir())
		t.Setenv("TAKO_TRAEFIK_DYNAMIC_DIR", t.TempDir())
		d := &Daemon{cfg: Config{StateFile: filepath.Join(t.TempDir(), "agent.json")}, executor: deploy.NewExecutor(nil)}
		go func() {
			for {
				if _, err := os.Stat(ready); err == nil {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			time.Sleep(100 * time.Millisecond) // the line is read by now
			runAction(t, d, "dep-1", "cancel-deploy")
		}()
		s := &taskStream{}
		d.handleTask(context.Background(), s, &takov1.MasterTask{TaskId: "dep-1", Task: &takov1.MasterTask_Deploy{
			Deploy: &takov1.DeployRequest{DeploymentId: "dep-1", ServiceName: "stack", EnvVars: map[string]string{
				"_TAKO_COMPOSE_FILE": "services:\n  web:\n    image: web\n",
			}},
		}})
		last := s.sent[len(s.sent)-1].GetDeployLog()
		if !last.GetIsError() || last.GetContainersReplaced() != want || !strings.Contains(last.GetMessage(), "it was cancelled") {
			t.Errorf("%s: last chunk = %v, want replaced %v", line, last, want)
		}
	}
}

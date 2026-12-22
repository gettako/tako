package orchestrator

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// holdDeploys makes every deployment wait until its channel is closed, then succeed.
func (r *moveRig) holdDeploys() func(depID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	gates := map[string]chan struct{}{}
	gate := func(depID string) chan struct{} {
		r.mu.Lock()
		defer r.mu.Unlock()
		if gates[depID] == nil {
			gates[depID] = make(chan struct{})
		}
		return gates[depID]
	}
	r.deploy = func(depID string) []*takov1.DeployLogChunk {
		<-gate(depID)
		return []*takov1.DeployLogChunk{{DeploymentId: depID, Step: "Live", Message: "serving"}}
	}
	return func(depID string) { close(gate(depID)) }
}

func (r *moveRig) waitFor(what string, ok func() bool) {
	r.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			r.t.Fatalf("%s did not happen; tasks: %s", what, r.tasks())
		}
	}
}

func (r *moveRig) waitDeployment(id, status string) {
	r.t.Helper()
	r.waitFor(id+" "+status, func() bool { return r.str("SELECT status FROM deployments WHERE id = ?", id) == status })
}

// Regression test for #244: three quick pushes built and deployed every commit in turn.
func TestOnlyTheNewestQueuedPushIsDeployed(t *testing.T) {
	rig := newMoveRig(t)
	rig.exec(`UPDATE services SET repository = 'https://git.test/app.git' WHERE id = 's'`)
	finish := rig.holdDeploys()
	ctx := context.Background()
	push := func(commit string) string {
		t.Helper()
		dep, err := rig.orch.TriggerPushDeploy(ctx, "s", "main", commit)
		if err != nil {
			t.Fatal(err)
		}
		return dep.ID
	}
	first := push("aaaaaaa1")
	rig.waitFor("the first deploy", func() bool { return rig.tasks() == "a deploy aaaaaaa1" })
	second := push("bbbbbbb2")
	manual, err := rig.orch.TriggerDeployWithParams(ctx, "s", "main", "ddddddd4")
	if err != nil {
		t.Fatal(err)
	}
	third := push("ccccccc3")

	finish(manual.ID)
	finish(third)
	finish(first)
	rig.waitDeployment(third, "live")
	if got := rig.tasks(); got != "a deploy aaaaaaa1, a deploy ddddddd4, a deploy ccccccc3" {
		t.Errorf("tasks = %s", got)
	}
	dep, err := rig.orch.GetDeployment(ctx, second)
	if err != nil {
		t.Fatal(err)
	}
	var steps []DeploymentStepJSON
	if err := json.Unmarshal([]byte(dep.Steps), &steps); err != nil {
		t.Fatal(err)
	}
	if dep.Status != "skipped" || !dep.FinishedAt.Valid || !strings.Contains(dep.Logs, "a newer push (ccccccc) is deployed instead") {
		t.Errorf("second push = %s, finished %v, logs %q", dep.Status, dep.FinishedAt, dep.Logs)
	}
	for _, s := range steps {
		if s.Status == "running" {
			t.Errorf("a skipped deployment has a running step: %+v", steps)
		}
	}
}

// Regression test for #269: scaling took the commit of the service, which a deploy in flight or a
// failed one may already have changed. It also covers #277: a new replica count is applied, and a
// revision that goes live while the scaling waits is kept.
func TestScalingRedeploysTheLiveRevision(t *testing.T) {
	rig := newMoveRig(t)
	rig.exec(`UPDATE services SET repository = 'https://git.test/app.git', commit_hash = 'badbad00', replicas = 3 WHERE id = 's'`)
	finish := rig.holdDeploys()
	ctx := context.Background()

	rig.orch.applyReplicas(ctx, "s")
	rig.waitFor("the autoscale deploy", func() bool { return rig.tasks() == "a deploy c0ffee11" })
	finish(rig.str("SELECT id FROM deployments WHERE trigger = 'autoscale'"))
	rig.waitFor("the end of it", func() bool {
		return rig.str("SELECT status FROM deployments WHERE trigger = 'autoscale'") == "live"
	})

	rig.exec(`UPDATE services SET commit_hash = 'badbad00' WHERE id = 's'`)
	next, err := rig.orch.TriggerDeployWithParams(ctx, "s", "main", "deadbee2")
	if err != nil {
		t.Fatal(err)
	}
	if err := rig.orch.ApplyReplicas(ctx, "s"); err != nil {
		t.Fatal(err)
	}
	scale := rig.str("SELECT id FROM deployments WHERE trigger = 'scale'")
	if got := rig.str("SELECT commit_hash FROM deployments WHERE id = ?", scale); got != "c0ffee11" {
		t.Errorf("queued with commit %s, want the live one", got)
	}
	finish(next.ID)
	finish(scale)
	rig.waitDeployment(scale, "live")
	if got := rig.tasks(); got != "a deploy c0ffee11, a deploy deadbee2, a deploy deadbee2" {
		t.Errorf("tasks = %s", got)
	}
	if commit, url := rig.str("SELECT commit_hash FROM deployments WHERE id = ?", scale), rig.str("SELECT url FROM deployments WHERE id = ?", scale); commit != "deadbee2" || !strings.Contains(url, "deadbee2-") {
		t.Errorf("scale deployment = %s %s", commit, url)
	}
}

// Regression test for #243: a deployment that ended without a result lost its steps and times.
func TestFailedDeploymentKeepsItsSteps(t *testing.T) {
	rig := newMoveRig(t)
	rig.exec(`INSERT INTO deployments (id, service_id, status, logs, created_at) VALUES ('d1', 's', 'deploying', 'cloned', datetime('now', '-1 minute'))`)
	rig.orch.failDeployment(context.Background(), "d1", "Deployment timeout after 15 minutes", []DeploymentStepJSON{
		{Name: "Clone", Status: "success"}, {Name: "Deploy", Status: "running", StartedAt: formatStepTime(time.Now().Add(-time.Minute))},
	})
	dep, err := rig.orch.GetDeployment(context.Background(), "d1")
	if err != nil {
		t.Fatal(err)
	}
	var steps []DeploymentStepJSON
	if err := json.Unmarshal([]byte(dep.Steps), &steps); err != nil {
		t.Fatal(err)
	}
	if dep.Status != "failed" || !dep.FinishedAt.Valid || dep.DurationMs < 50_000 || !strings.Contains(dep.Logs, "cloned") || !strings.Contains(dep.Logs, "timeout after 15") {
		t.Errorf("deployment = %+v", dep)
	}
	if len(steps) != 2 || steps[1].Status != "failed" || steps[1].FinishedAt == "" || steps[1].DurationMS < 50_000 {
		t.Errorf("steps = %+v", steps)
	}
}

// Regression test for #275: services of one repository shared the preview host of a commit.
func TestPreviewHostNamesTheService(t *testing.T) {
	host := func(slug string) string {
		h, url := buildPreviewURL(slug, "abcdef1234567", "dep-1", "10.0.0.1:22")
		if url != "http://"+h {
			t.Errorf("url = %s", url)
		}
		return h
	}
	if got := host("web-2"); got != "abcdef12-web-2.10-0-0-1.sslip.io" {
		t.Errorf("host = %s", got)
	}
	if host("api") == host("web") {
		t.Error("two services share a preview host")
	}
	long := strings.Repeat("a", 60)
	a, b := host(long+"-1"), host(long+"-2")
	if a == b {
		t.Error("two long names share a preview host")
	}
	for _, h := range []string{a, b} {
		if label, _, _ := strings.Cut(h, "."); len(label) > 63 {
			t.Errorf("%s is %d characters, a DNS label has at most 63", label, len(label))
		}
	}
}

// Regression test for #245 and #277: a Compose stack has no replicas to scale.
func TestAutoscalerLeavesComposeAlone(t *testing.T) {
	rig := newMoveRig(t)
	rig.exec(`UPDATE services SET type = 'compose', compose_file = 'services: {web: {image: web}}', auto_scaling_enabled = 1, min_replicas = 3, max_replicas = 5, replicas = 1 WHERE id = 's'`)
	if _, err := rig.orch.Heartbeat(context.Background(), &takov1.HeartbeatRequest{NodeId: "a", Containers: []*takov1.ContainerTelemetry{{ServiceId: "s", CpuPercent: 99}}}); err != nil {
		t.Fatal(err)
	}
	rig.orch.evaluateAutoScaling(context.Background())
	if got := rig.str("SELECT replicas FROM services WHERE id = 's'"); got != "1" {
		t.Errorf("replicas = %s", got)
	}
}

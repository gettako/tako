package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// serviceRig is a node with Traefik and a connected agent that answers every task, and a project.
func serviceRig(t *testing.T) *alertRig {
	rig := newAlertRig(t)
	rig.exec(`UPDATE nodes SET ingress_status = 'active' WHERE id = 'n1'`)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	tasks := make(chan *takov1.MasterTask, 16)
	sess := rig.orch.RegisterAgentSession("n1", tasks)
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go func() {
		for {
			select {
			case <-done:
				return
			case task := <-tasks:
				if task.GetContainerAction() != nil {
					sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.GetTaskId(), Result: &takov1.AgentTaskResult_ContainerActionResult{
						ContainerActionResult: &takov1.ContainerActionResponse{Success: true},
					}})
				}
				if d := task.GetDeploy(); d != nil {
					sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.GetTaskId(), Result: &takov1.AgentTaskResult_DeployLog{
						DeployLog: &takov1.DeployLogChunk{DeploymentId: d.GetDeploymentId(), Step: "Live", Message: "ok"},
					}})
				}
			}
		}
	}()
	return rig
}

func (r *alertRig) service(method, path, body string, want int) (res ServiceResponse) {
	r.t.Helper()
	rec := r.request(method, path, body)
	if rec.Code != want {
		r.t.Fatalf("%s %s %s = %d %s, want %d", method, path, body, rec.Code, rec.Body, want)
	}
	if want < 300 {
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			r.t.Fatal(err)
		}
	}
	return res
}

func (r *alertRig) text(q string, args ...any) (s string) {
	r.t.Helper()
	if err := r.orch.DB().QueryRow(q, args...).Scan(&s); err != nil {
		r.t.Fatal(err)
	}
	return s
}

const storedDomains = `SELECT COALESCE(group_concat(domain || ' ' || port || ' ' || ssl || ' ' || is_primary || ' ' || target_service, ', '), '')
	FROM (SELECT * FROM service_domains WHERE service_id = ? ORDER BY rowid)`

// Regression test for #273: domains given at creation were stored with port 80, all as primary.
func TestCreateServiceStoresItsDomains(t *testing.T) {
	rig := serviceRig(t)
	app := rig.service("POST", "/services", `{"projectId":"p","nodeId":"n1","name":"web","type":"app","image":"web:1","ports":[3000],"domains":["web.test","www.web.test","*.web.test","localhost"]}`, 201)
	if got := rig.text(storedDomains, app.ID); got != "web.test 3000 1 1 , www.web.test 3000 1 0 , *.web.test 3000 0 0 , localhost 3000 0 0 " {
		t.Errorf("domains = %q", got)
	}
	stack := rig.service("POST", "/services", `{"projectId":"p","nodeId":"n1","name":"stack","type":"compose","composeFile":"services:\n  app:\n    image: app\n    expose: [8080]\n","domains":["stack.test"]}`, 201)
	if got := rig.text(storedDomains, stack.ID); got != "stack.test 8080 1 1 app" {
		t.Errorf("domains = %q", got)
	}
	db := rig.service("POST", "/services", `{"projectId":"p","nodeId":"n1","name":"db","type":"database","databaseType":"postgres","domains":["db.test"]}`, 201)
	if len(db.Domains) != 0 {
		t.Errorf("a database shows the domains %v, which are not stored", db.Domains)
	}
}

// Regression test for #273: a domain of another service was dropped, and the answer still listed it.
func TestCreateServiceRefusesATakenDomain(t *testing.T) {
	rig := serviceRig(t)
	rig.service("POST", "/services", `{"projectId":"p","nodeId":"n1","name":"web","type":"app","image":"web:1","domains":["web.test"]}`, 201)
	rec := rig.request("POST", "/services", `{"projectId":"p","nodeId":"n1","name":"other","type":"app","image":"web:1","domains":["other.test","web.test"]}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "domain already exists: web.test") {
		t.Errorf("create = %d %s", rec.Code, rec.Body)
	}
	if got := rig.text(`SELECT (SELECT COUNT(*) FROM services WHERE slug = 'other') || ' ' || (SELECT COUNT(*) FROM service_domains WHERE domain = 'other.test')`); got != "0 0" {
		t.Errorf("services and domains left behind = %s", got)
	}
}

// Regression test for #278: HTTPS was accepted for names that can never have a certificate.
func TestDomainsWithoutACertificateRefuseHTTPS(t *testing.T) {
	rig := serviceRig(t)
	id := rig.service("POST", "/services", `{"projectId":"p","nodeId":"n1","name":"web","type":"app","image":"web:1"}`, 201).ID
	for _, domain := range []string{"*.web.test", "localhost"} {
		if rec := rig.request("POST", "/services/"+id+"/domains", `{"domain":"`+domain+`","ssl":true}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "cannot use HTTPS") {
			t.Errorf("add %s = %d %s", domain, rec.Code, rec.Body)
		}
		if rec := rig.request("PATCH", "/services/"+id, `{"domains":[{"domain":"`+domain+`","ssl":true}]}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "cannot use HTTPS") {
			t.Errorf("save %s = %d %s", domain, rec.Code, rec.Body)
		}
	}
	if rec := rig.request("POST", "/services/"+id+"/domains", `{"domain":"*.web.test","ssl":false}`); rec.Code != 201 {
		t.Errorf("without HTTPS = %d %s", rec.Code, rec.Body)
	}

	// One that is stored from before does not block other changes, and no longer claims HTTPS.
	rig.exec(`UPDATE service_domains SET ssl = 1`)
	var listed []ServiceDomainResponse
	if err := json.Unmarshal(rig.request("GET", "/services/"+id+"/domains", "").Body.Bytes(), &listed); err != nil || len(listed) != 1 || listed[0].SSL {
		t.Errorf("listed = %+v %v", listed, err)
	}
	rig.service("PATCH", "/services/"+id, `{"domains":[{"domain":"*.web.test","ssl":true},{"domain":"web.test","ssl":true,"isPrimary":true}]}`, 200)
	if got := rig.text(storedDomains, id); got != "*.web.test 80 0 0 , web.test 80 1 1 " {
		t.Errorf("domains = %q", got)
	}
}

// Regression test for #245: limits of a Compose service were saved and shown, and no container had
// them. The same goes for replicas (#277).
func TestComposeServiceHasNoLimitsOrReplicas(t *testing.T) {
	rig := serviceRig(t)
	const stack = `"projectId":"p","nodeId":"n1","type":"compose","composeFile":"services:\n  app:\n    image: app\n"`
	created := rig.service("POST", "/services", `{"name":"stack",`+stack+`,"replicas":1,"limits":{"cpuCores":1,"memoryMb":512}}`, 201)
	if created.Limits.CPUCores != 0 || created.Limits.MemoryMB != 0 || !strings.Contains(created.Warning, "mem_limit") {
		t.Errorf("created = %+v %q", created.Limits, created.Warning)
	}
	if plain := rig.service("POST", "/services", `{"name":"plain",`+stack+`}`, 201); plain.Warning != "" || plain.Limits.MemoryMB != 0 {
		t.Errorf("created without limits = %+v %q", plain.Limits, plain.Warning)
	}
	rig.service("POST", "/services", `{"name":"many",`+stack+`,"replicas":2}`, 400)

	rig.exec(`UPDATE services SET cpu_limit = 1, memory_limit_mb = 512, swap_limit_mb = 512, replicas = 3 WHERE id = ?`, created.ID)
	if got := rig.service("GET", "/services/"+created.ID, "", 200); got.Limits.CPUCores != 0 || got.Limits.MemoryMB != 0 || got.Limits.SwapMB != 0 || got.Replicas != 1 {
		t.Errorf("stored from before = %+v, %d replicas", got.Limits, got.Replicas)
	}
	for body, want := range map[string]string{
		`{"limits":{"memoryMb":1024}}`:                        "mem_limit",
		`{"limits":{"cpuCores":2}}`:                           "cpus",
		`{"replicas":2}`:                                      "deploy.replicas",
		`{"autoScaling":{"enabled":true}}`:                    "deploy.replicas",
		`{"autoScaling":{"enabled":false}}`:                   "",
		`{"replicas":1,"limits":{"cpuCores":0,"memoryMb":0}}`: "",
	} {
		rec := rig.request("PATCH", "/services/"+created.ID, body)
		if refused := rec.Code == 400; refused != (want != "") || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s = %d %s", body, rec.Code, rec.Body)
		}
	}
}

// Regression test for #277: a new replica count was saved and never reached the containers.
func TestReplicaChangeIsAppliedToARunningService(t *testing.T) {
	rig := serviceRig(t)
	id := rig.service("POST", "/services", `{"projectId":"p","nodeId":"n1","name":"web","type":"app","image":"web:1"}`, 201).ID
	scales := func() string {
		return rig.text(`SELECT COUNT(*) FROM deployments WHERE service_id = ? AND trigger = 'scale'`, id)
	}
	rig.service("PATCH", "/services/"+id, `{"replicas":2}`, 200)
	if scales() != "0" {
		t.Error("a service that was never deployed was deployed")
	}

	rig.exec(`INSERT INTO deployments (id, service_id, status) VALUES ('live', ?, 'live')`, id)
	rig.exec(`UPDATE services SET status = 'healthy' WHERE id = ?`, id)
	rig.service("PATCH", "/services/"+id, `{"replicas":2}`, 200)
	if scales() != "0" {
		t.Error("an unchanged count started a deployment")
	}
	if res := rig.service("PATCH", "/services/"+id, `{"replicas":3}`, 200); res.Warning != "" || scales() != "1" {
		t.Errorf("warning %q, %s scale deployments", res.Warning, scales())
	}
	for deadline := time.Now().Add(5 * time.Second); rig.text(`SELECT status FROM deployments WHERE trigger = 'scale'`) != "live"; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the scale deployment did not go live")
		}
	}

	rig.exec(`UPDATE nodes SET draining = 1 WHERE id = 'n1'`)
	if res := rig.service("PATCH", "/services/"+id, `{"replicas":4}`, 200); !strings.Contains(res.Warning, "still runs 3 replicas") || !strings.Contains(res.Warning, "drained") {
		t.Errorf("warning = %q", res.Warning)
	}
	rig.exec(`UPDATE nodes SET draining = 0 WHERE id = 'n1'`)
	rig.exec(`UPDATE services SET status = 'stopped' WHERE id = ?`, id)
	rig.service("PATCH", "/services/"+id, `{"replicas":5}`, 200)
	if scales() != "1" {
		t.Error("a stopped service was started")
	}
}

// Regression test for #290: variables were saved, the redeploy was refused, and nobody was told.
func TestEnvSaveReportsARefusedRedeploy(t *testing.T) {
	rig := serviceRig(t)
	id := rig.service("POST", "/services", `{"projectId":"p","nodeId":"n1","name":"web","type":"app","image":"web:1"}`, 201).ID
	rig.exec(`UPDATE services SET status = 'healthy' WHERE id = ?`, id)
	rig.exec(`UPDATE nodes SET draining = 1 WHERE id = 'n1'`)

	rec := rig.request("PUT", "/services/"+id+"/env", `[{"key":"A","value":"1"}]`)
	if h := rec.Header(); rec.Code != 200 || h.Get("X-Tako-Redeploy-Triggered") != "false" || !strings.Contains(h.Get("X-Tako-Redeploy-Error"), "drained") {
		t.Errorf("put = %d %v", rec.Code, rec.Header())
	}
	if res := rig.service("PATCH", "/services/"+id, `{"envVars":[{"key":"A","value":"2"}]}`, 200); !strings.Contains(res.Warning, "keep the old variables") {
		t.Errorf("warning = %q", res.Warning)
	}
	if got := rig.text(`SELECT COUNT(*) FROM service_env_vars WHERE service_id = ?`, id); got != "1" {
		t.Errorf("%s variables stored", got)
	}
	rig.exec(`UPDATE nodes SET draining = 0 WHERE id = 'n1'`)
	rec = rig.request("PUT", "/services/"+id+"/env", `[{"key":"A","value":"3"}]`)
	if h := rec.Header(); h.Get("X-Tako-Redeploy-Triggered") != "true" || h.Get("X-Tako-Redeploy-Error") != "" {
		t.Errorf("put = %d %v", rec.Code, h)
	}
}

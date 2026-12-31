package api

import (
	"encoding/json"
	"strings"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestNodeDiagnostics(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('pd', 'pd', 'pd')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, image) VALUES ('sd', 'pd', 'n1', 'web', 'web', 'web')`)
	rig.exec(`INSERT INTO service_env_vars (id, service_id, key, value) VALUES ('e', 'sd', 'PASSWORD', 'hunter2')`)
	rig.exec(`INSERT INTO service_domains (id, service_id, domain, ssl) VALUES ('dd', 'sd', 'web.example.com', 1)`)
	rig.exec(`INSERT INTO domain_certificates (domain, service_id, not_before, not_after, checked_at) VALUES ('web.example.com', 'sd', '2020-01-01T00:00:00Z', '2020-04-01T00:00:00Z', '2020-03-01T00:00:00Z')`)
	rig.exec(`UPDATE nodes SET name = 'alpha' || char(10) || '# forged' WHERE id = 'n1'`)
	report := func(want ...string) string {
		t.Helper()
		rec := rig.request("GET", "/nodes/n1/diagnostics", "")
		var out NodeDiagnostics
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		for _, w := range want {
			if !strings.Contains(out.Report, w) {
				t.Errorf("%q is not in\n%s", w, out.Report)
			}
		}
		if strings.Contains(out.Report, "hunter2") || strings.Contains(out.Report, "\n# forged") {
			t.Errorf("must not be in\n%s", out.Report)
		}
		return out.Report
	}
	if rec := rig.request("GET", "/nodes/none/diagnostics", ""); rec.Code != 404 {
		t.Errorf("no such node = %d", rec.Code)
	}
	report("alpha # forged", "NOT connected", "## Not measured", "- web.example.com: expired, expires 2020-04-01T00:00:00Z")

	tasks := make(chan *takov1.MasterTask, 1)
	sess := rig.orch.RegisterAgentSession("n1", tasks)
	defer close(tasks)
	answer := &takov1.ContainerActionResponse{}
	go func() {
		for task := range tasks {
			if a := task.GetContainerAction().GetAction(); a != "diagnostics" {
				t.Errorf("asked for %s", a)
			}
			sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.TaskId, Result: &takov1.AgentTaskResult_ContainerActionResult{ContainerActionResult: answer}})
		}
	}()
	up := `{"name":"tako-app-api-1","state":"running","status":"Up 2 hours (healthy)"}`
	answer = &takov1.ContainerActionResponse{Success: true, Message: `{"docker":"29.1.0","storage":"overlay2","diskFreeMb":500,"diskTotalMb":1000,"containers":[` + up + `],"others":2,"checks":[{"address":"ghcr.io:443"}]}`}
	report("Agent connection: connected", "Disk: 500 MB free of 1000 MB", "Version: 29.1.0, overlay2", "1 running, 0 not running", "Other containers: 2", "- ghcr.io:443: ok")
	answer = &takov1.ContainerActionResponse{Success: true, Message: `{"containers":[` + up + `,{"name":"tako-app-web-1","state":"exited","status":"Exited (1) 5 minutes ago"}],"checks":[{"address":"ghcr.io:443","error":"no route to host"}]}`}
	got := report("1 running, 1 not running", "- `tako-app-web-1`: Exited (1) 5 minutes ago", "- ghcr.io:443: no route to host")
	if strings.Index(got, "tako-app-web-1") > strings.Index(got, "tako-app-api-1") {
		t.Errorf("the stopped container comes first in\n%s", got)
	}
	answer = &takov1.ContainerActionResponse{Success: true, Message: `{"dockerError":"cannot connect"}`}
	report("- Error: cannot connect")
	answer = &takov1.ContainerActionResponse{Message: "unsupported action: diagnostics"}
	report("too old")
}

func TestAskingANode(t *testing.T) {
	for action, answers := range map[string][]string{
		"ingress-ports": {`[{"port":443,"name":"dokploy-traefik","container":true}]`, `[]`},
		"disk-usage":    {`{"images":9,"containers":1,"volumes":7,"buildCache":5,"logs":6,"prunable":4}`},
	} {
		t.Run(action, func(t *testing.T) {
			rig := newAlertRig(t)
			ask := func(code int, want string) {
				t.Helper()
				if rec := rig.request("GET", "/nodes/n1/"+action, ""); rec.Code != code || !strings.Contains(rec.Body.String(), want) {
					t.Errorf("%d %s, want %d %s", rec.Code, rec.Body, code, want)
				}
			}
			ask(409, "offline")
			tasks := make(chan *takov1.MasterTask, 1)
			sess := rig.orch.RegisterAgentSession("n1", tasks)
			defer close(tasks)
			answer := &takov1.ContainerActionResponse{}
			go func() {
				for task := range tasks {
					if a := task.GetContainerAction().GetAction(); a != action {
						t.Errorf("asked for %s", a)
					}
					sess.HandleResult(&takov1.AgentTaskResult{TaskId: task.TaskId, Result: &takov1.AgentTaskResult_ContainerActionResult{ContainerActionResult: answer}})
				}
			}()
			for _, text := range answers {
				answer = &takov1.ContainerActionResponse{Success: true, Message: text}
				ask(200, text)
			}
			answer = &takov1.ContainerActionResponse{Message: "unsupported action: " + action}
			ask(502, "too old")
		})
	}
}

// Fugu checks what Traefik passes on. Without Traefik it cannot be turned on, only off (#612).
func TestServiceFuguNeedsIngress(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('pf', 'pf', 'pf')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, image) VALUES ('sf', 'pf', 'n1', 'web', 'web', 'web')`)
	put := func(mode string, code int) {
		t.Helper()
		if rec := rig.request("PUT", "/services/sf/fugu", `{"mode":"`+mode+`","profile":"standard"}`); rec.Code != code {
			t.Errorf("%s = %d %s, want %d", mode, rec.Code, rec.Body, code)
		}
	}
	rig.exec(`UPDATE nodes SET ingress_status = 'disabled'`)
	put("block", 400)
	rig.exec(`UPDATE nodes SET ingress_status = 'active'`)
	put("block", 200)
	rig.exec(`UPDATE nodes SET ingress_status = 'disabled'`)
	put("monitor", 200)
	put("off", 200)
	put("monitor", 400)
}

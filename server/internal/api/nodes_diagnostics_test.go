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

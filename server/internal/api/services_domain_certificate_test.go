package api

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
	"gopkg.in/yaml.v3"
)

func TestAskingForACertificateAgain(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('pc', 'pc', 'pc')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, image) VALUES ('sc', 'pc', 'n1', 'web', 'web', 'web')`)
	stamp := func(days int) string {
		return time.Now().Add(time.Duration(days) * 24 * time.Hour).UTC().Format(time.RFC3339)
	}
	for name, c := range map[string][3]string{ // not before, not after, problem
		"missing.example.com": {stamp(-1), stamp(300), "default"},
		"late.example.com":    {stamp(-70), stamp(20), ""},
		"fine.example.com":    {stamp(-1), stamp(89), ""},
	} {
		rig.exec(`INSERT INTO service_domains (id, service_id, domain) VALUES (?, 'sc', ?)`, "id-"+name, name)
		rig.exec(`INSERT INTO domain_certificates (domain, service_id, not_before, not_after, problem, reason, checked_at) VALUES (?, 'sc', ?, ?, ?, 'acme: error:rateLimited', ?)`, name, c[0], c[1], c[2], stamp(0))
	}
	const path = "/services/sc/domains/"
	is := func(domain, body string, code int, want string) {
		t.Helper()
		rec := rig.request("POST", path+domain+"/certificate", body)
		if rec.Code != code || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s %s = %d %s, want %d %s", domain, body, rec.Code, rec.Body, code, want)
		}
	}
	is("missing.example.com", `{}`, 503, "offline")

	var mu sync.Mutex
	var asked []string
	tasks := make(chan *takov1.MasterTask, 8)
	session := rig.orch.RegisterAgentSession("n1", tasks)
	go func() {
		for task := range tasks {
			action := task.GetContainerAction().GetAction()
			mu.Lock()
			asked = append(asked, action)
			mu.Unlock()
			session.HandleResult(&takov1.AgentTaskResult{TaskId: task.TaskId, Result: &takov1.AgentTaskResult_ContainerActionResult{
				ContainerActionResult: &takov1.ContainerActionResponse{Success: true, Message: `{"files":[{"name":"tako-certificate-retry.yml"}]}`},
			}})
		}
	}()
	last := func() string {
		mu.Lock()
		defer mu.Unlock()
		return asked[len(asked)-1]
	}
	written := func() string {
		t.Helper()
		payload, ok := strings.CutPrefix(last(), "traefik-files:")
		var req traefikFilesRequest
		if !ok || json.Unmarshal([]byte(payload), &req) != nil || req.Op != "write" || req.Name != certificateRetryFile {
			t.Fatalf("asked the node for %s", last())
		}
		var file struct {
			HTTP map[string]any `yaml:"http"`
		}
		if err := yaml.Unmarshal([]byte(req.Content), &file); err != nil || len(file.HTTP) != 1 || file.HTTP["middlewares"] == nil {
			t.Errorf("it is more than a middleware: %v %s", err, req.Content)
		}
		return req.Content
	}
	is("missing.example.com", `{}`, 202, "true")
	first := written()
	is("id-missing.example.com", `{}`, 202, "true")
	if written() == first {
		t.Error("the same content is no change for Traefik")
	}
	is("late.example.com", `{}`, 409, "restartTraefik")
	is("late.example.com", `{"restartTraefik":true}`, 202, "true")
	if last() != "reload-traefik" {
		t.Errorf("asked the node for %s", last())
	}
	before := len(asked)
	is("fine.example.com", `{"restartTraefik":true}`, 409, "does not wait")
	is("other.example.com", `{}`, 409, "does not wait")
	is("late.example.com", `{`, 400, "")
	if len(asked) != before {
		t.Errorf("asked the node for %v", asked[before:])
	}
	if rec := rig.request("GET", "/services/sc/domains", ""); strings.Count(rec.Body.String(), "Only waiting helps") != 2 {
		t.Errorf("reasons: %s", rec.Body)
	}
}

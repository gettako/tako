package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gettako.dev/tako/internal/orchestrator"
	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// Fugu came back after its removal when the browser did not wait for the end.
func TestARemovalOutlivesItsRequest(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO node_fugu (node_id) VALUES ('n1')`)
	tasks := make(chan *takov1.MasterTask, 4)
	session := rig.orch.RegisterAgentSession("n1", tasks)
	t.Cleanup(func() { rig.orch.UnregisterAgentSession("n1") })
	ctx, leave := context.WithCancel(t.Context())
	sent := make(chan string, 8)
	go func() {
		for task := range tasks {
			action := task.GetContainerAction()
			if action == nil {
				continue
			}
			leave()
			sent <- action.GetAction()
			if n, err := rig.orch.FuguNode(context.Background(), "n1"); err != nil || !n.Removing {
				t.Errorf("while it is removed: %+v %v", n, err)
			}
			session.HandleResult(&takov1.AgentTaskResult{TaskId: task.GetTaskId(), Result: &takov1.AgentTaskResult_ContainerActionResult{
				ContainerActionResult: &takov1.ContainerActionResponse{Success: true, Message: `{"stale":[]}`},
			}})
		}
	}()
	req := httptest.NewRequest("DELETE", "/api/v1/nodes/n1/fugu", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	rig.router.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"installed":false`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if len(sent) != 1 || !strings.Contains(<-sent, `"remove":true`) {
		t.Errorf("the node was asked %d more times", len(sent))
	}
	var audited int
	if err := rig.orch.DB().QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action = 'remove_fugu'`).Scan(&audited); err != nil || audited != 1 {
		t.Errorf("audited %d times, %v", audited, err)
	}
}

func TestServiceFuguAPI(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, type, image, status) VALUES
		('s', 'p', 'n1', 'web', 'web', 'image', 'nginx:1', 'healthy'), ('db', 'p', 'n1', 'db', 'db', 'database', 'postgres:18', 'healthy')`)
	get := func() (f ServiceFugu) {
		t.Helper()
		rec := rig.request("GET", "/services/s/fugu", "")
		if err := json.Unmarshal(rec.Body.Bytes(), &f); rec.Code != 200 || err != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return f
	}
	if f := get(); f.Mode != "off" || f.Profile != "standard" || f.Exclusions == nil || f.Node.Installed {
		t.Errorf("a new service = %+v", f)
	}
	if rec := rig.request("PUT", "/services/s/fugu", `{"mode":"block","profile":"strict","ban":"30m","exclusions":[{"path":"/a","rule":"native_rule:1"}]}`); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if f := get(); f.Mode != "block" || f.Profile != "strict" || f.Ban != "30m" || len(f.Exclusions) != 1 {
		t.Errorf("stored = %+v", f)
	}
	for body, code := range map[string]int{`{"mode":"blok","profile":"standard"}`: 400, `{`: 400} {
		if rec := rig.request("PUT", "/services/s/fugu", body); rec.Code != code {
			t.Errorf("%s = %d", body, rec.Code)
		}
	}
	if get().Mode != "block" {
		t.Error("a refused change was stored")
	}
	if rec := rig.request("PUT", "/services/db/fugu", `{"mode":"block","profile":"standard"}`); rec.Code != 400 {
		t.Errorf("a database = %d", rec.Code)
	}
	if rec := rig.request("GET", "/services/none/fugu", ""); rec.Code != 404 {
		t.Errorf("no service = %d", rec.Code)
	}

	rig.exec(`INSERT INTO fugu_events (id, service_id, at, action, client_ip, method, host, path, rules)
		VALUES ('x', 's', 1000, 'blocked', '192.0.2.1', 'GET', 'web.test', '/.env', '[{"name":"r","variables":["ARGS.id"]}]')`)
	if rec := rig.request("GET", "/services/s/fugu/events", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"variables":["ARGS.id"]`) {
		t.Errorf("events = %d %s", rec.Code, rec.Body)
	}
	places := testCountryDB(t)
	SetCountryDB(places)
	SetNetworkDB(places)
	t.Cleanup(func() { SetNetworkDB(nil) })
	rig.exec("UPDATE fugu_events SET client_ip = '103.10.4.9'")
	if rec := rig.request("GET", "/fugu/events", ""); !strings.Contains(rec.Body.String(), `"country":"ID","asn":64500,"asOwner":"Example Hosting"`) {
		t.Errorf("place of the address = %s", rec.Body)
	}
	if rec := rig.request("GET", "/services/s/fugu/events?before=1", ""); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("before the first = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("GET", "/fugu", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"inUse":true`) {
		t.Errorf("with events = %d %s", rec.Code, rec.Body)
	}
	for query, want := range map[string]int{"": 1, "?service=s&result=blocked&search=env": 1, "?service=db": 0, "?result=passed": 0} {
		var list []map[string]any
		rec := rig.request("GET", "/fugu/events"+query, "")
		if err := json.Unmarshal(rec.Body.Bytes(), &list); rec.Code != 200 || err != nil || len(list) != want {
			t.Errorf("%s = %d %s", query, rec.Code, rec.Body)
		}
	}
	if rec := rig.request("GET", "/fugu/events?grouped=true", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"count":1`) {
		t.Errorf("grouped = %d %s", rec.Code, rec.Body)
	}
	rig.exec(`UPDATE fugu_events SET at = unixepoch('subsec') * 1000`)
	if rec := rig.request("GET", "/fugu/hours?days=7&service=s", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"stopped":1,"banned":0,"passed":0`) {
		t.Errorf("hours = %d %s", rec.Code, rec.Body)
	}
	rig.orch.SetCountryResolver(places.Country)
	if rec := rig.request("GET", "/fugu/countries", ""); strings.TrimSpace(rec.Body.String()) != `[{"country":"ID","events":1,"addresses":1}]` {
		t.Errorf("countries = %d %s", rec.Code, rec.Body)
	}
	today := "?from=" + time.Now().UTC().Add(-time.Hour).Format(time.RFC3339) + "&until=" + time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	if rec := rig.request("GET", "/fugu/sources"+today, ""); strings.TrimSpace(rec.Body.String()) != `{"requests":1,"addresses":[{"address":"103.10.4.9","country":"ID","asOwner":"Example Hosting","events":1}]}` {
		t.Errorf("sources = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("GET", "/fugu/sources"+today+"&project=none", ""); strings.TrimSpace(rec.Body.String()) != `{"requests":0,"addresses":[]}` {
		t.Errorf("sources of no project = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("GET", "/fugu/sources?from=today", ""); rec.Code != 400 {
		t.Errorf("sources without a time = %d", rec.Code)
	}
	for _, query := range []string{"days=0", "days=15", "days=x", "result=x", "country=id"} {
		for _, path := range []string{"hours", "countries"} {
			if rec := rig.request("GET", "/fugu/"+path+"?"+query, ""); rec.Code != 400 {
				t.Errorf("%s of %s = %d", path, query, rec.Code)
			}
		}
	}
	if rec := rig.request("GET", "/fugu/events?result=x", ""); rec.Code != 400 {
		t.Errorf("a wrong result = %d", rec.Code)
	}
	if rec := rig.request("GET", "/services/s/fugu/events?before=x", ""); rec.Code != 400 {
		t.Errorf("a wrong page = %d", rec.Code)
	}
}

func TestNodeFuguAPI(t *testing.T) {
	rig := newAlertRig(t)
	if rec := rig.request("GET", "/fugu", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"inUse":false`) {
		t.Errorf("nobody uses it = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("GET", "/nodes", ""); rec.Code != 200 || strings.Contains(rec.Body.String(), `"fugu"`) {
		t.Errorf("a node without Fugu = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("GET", "/nodes/n1/fugu", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"installed":false`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("GET", "/nodes/n1/fugu/usage", ""); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("no usage yet = %d %s", rec.Code, rec.Body)
	}
	if rec := rig.request("GET", "/nodes/none/fugu/usage", ""); rec.Code != 404 {
		t.Errorf("the usage of no node = %d", rec.Code)
	}
	if rec := rig.request("POST", "/nodes/n1/fugu", ""); rec.Code != 409 {
		t.Errorf("an offline node = %d", rec.Code)
	}
	if rec := rig.request("POST", "/nodes/n1/fugu/update", ""); rec.Code != 404 {
		t.Errorf("updating what is not there = %d", rec.Code)
	}
	rig.exec(`UPDATE nodes SET ingress_status = 'disabled'`)
	if rec := rig.request("POST", "/nodes/n1/fugu", ""); rec.Code != 400 {
		t.Errorf("a node without Traefik = %d", rec.Code)
	}
	if rec := rig.request("DELETE", "/nodes/n1/fugu", ""); rec.Code != 502 {
		t.Errorf("removing from an offline node = %d", rec.Code)
	}
	if rec := rig.request("GET", "/nodes/none/fugu", ""); rec.Code != 404 {
		t.Errorf("no node = %d", rec.Code)
	}
}

func TestHowLongFuguEventsAreKept(t *testing.T) {
	rig := newAlertRig(t)
	now := time.Now()
	event := func(id, ip string, age int) {
		rig.exec(fmt.Sprintf(`INSERT INTO fugu_events (id, service_id, at, action, client_ip, method, host, path, rules) VALUES ('%s', 's', %d, 'blocked', '%s', 'GET', 'a.test', '/', '[]')`,
			id, now.AddDate(0, 0, -age).UnixMilli(), ip))
	}
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, type, image, status) VALUES ('s', 'p', 'n1', 'web', 'web', 'image', 'nginx:1', 'healthy')`)
	event("new", "192.0.2.1", 1)
	event("old", "192.0.2.1", 5)
	event("other", "192.0.2.2", 1)
	count := func() (n int) {
		if err := rig.orch.DB().QueryRow(`SELECT COUNT(*) FROM fugu_events`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	keeps := func(want string) {
		t.Helper()
		if rec := rig.request("GET", "/fugu", ""); !strings.Contains(rec.Body.String(), `"eventDays":`+want+`,`) {
			t.Errorf("%s, want %s", rec.Body, want)
		}
	}
	keeps("14")
	t.Setenv("TAKO_FUGU_EVENT_DAYS", "30")
	keeps("30")
	for _, bad := range []string{`{"eventDays":0}`, `{"eventDays":366}`, `{`} {
		if rec := rig.request("PUT", "/fugu", bad); rec.Code != 400 {
			t.Errorf("%s = %d", bad, rec.Code)
		}
	}
	if rec := rig.request("PUT", "/fugu", `{"eventDays":3}`); rec.Code != 200 || count() != 2 {
		t.Fatalf("%d %s, %d events", rec.Code, rec.Body, count())
	}
	keeps("3") // before the variable

	// The node cannot be asked, and that is said.
	rig.exec(`INSERT INTO node_fugu (node_id) VALUES ('n1')`)
	for _, bad := range []string{`{"address":"192.0.2.0/24"}`, `{"address":"x"}`, `{}`} {
		if rec := rig.request("POST", "/fugu/events/forget", bad); rec.Code != 400 || count() != 2 {
			t.Errorf("%s = %d", bad, rec.Code)
		}
	}
	rec := rig.request("POST", "/fugu/events/forget", `{"address":"::ffff:192.0.2.1"}`)
	var done orchestrator.FuguForgotten
	if err := json.Unmarshal(rec.Body.Bytes(), &done); err != nil || rec.Code != 200 || done.Events != 1 || len(done.Failed) != 1 || done.Failed[0].Error == "" || count() != 1 {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}

	tasks := make(chan *takov1.MasterTask, 1)
	session := rig.orch.RegisterAgentSession("n1", tasks)
	t.Cleanup(func() { rig.orch.UnregisterAgentSession("n1") })
	go func() {
		for task := range tasks {
			if action := task.GetContainerAction(); action != nil {
				session.HandleResult(&takov1.AgentTaskResult{TaskId: task.GetTaskId(), Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Success: action.GetAction() == "fugu-forget:192.0.2.1", Message: action.GetAction()},
				}})
			}
		}
	}()
	if rec := rig.request("POST", "/fugu/events/forget", `{"address":"192.0.2.1"}`); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"events":0,"failed":[]}` {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	var audited, named int
	if err := rig.orch.DB().QueryRow(`SELECT COUNT(*), COALESCE(SUM(metadata LIKE '%192.0.2%'), 0) FROM audit_logs WHERE action = 'delete_fugu_address'`).Scan(&audited, &named); err != nil || audited != 2 || named != 0 {
		t.Errorf("audited %d times, %d with the address, %v", audited, named, err)
	}
}

func TestBanningAndLiftingAnAddress(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('pb', 'pb', 'pb')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, image) VALUES ('sb', 'pb', 'n1', 'web', 'web', 'web')`)
	const path = "/services/sb/fugu/bans"
	is := func(method, path, body string, code int, want string) string {
		t.Helper()
		rec := rig.request(method, path, body)
		if rec.Code != code || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s %s %s = %d %s", method, path, body, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	is("POST", path, `{"address":"192.0.2.1","minutes":60}`, 400, "not installed")
	rig.exec(`INSERT INTO node_fugu (node_id) VALUES ('n1')`)
	is("POST", path, `{"address":"192.0.2.1","minutes":60}`, 400, "Block mode")
	rig.exec(`INSERT INTO service_fugu (service_id, settings) VALUES ('sb', '{"mode":"block","profile":"standard"}')`)
	for _, bad := range []string{`{`, `{"minutes":60}`, `{"address":"192.0.2.0/24","minutes":60}`, `{"address":"192.0.2.1"}`, `{"address":"192.0.2.1","minutes":-1}`, `{"address":"192.0.2.1","minutes":9000000000000000000}`} {
		is("POST", path, bad, 400, "")
	}
	is("POST", "/services/none/fugu/bans", `{"address":"192.0.2.1","minutes":60}`, 404, "")
	var out ServiceFugu
	if err := json.Unmarshal([]byte(is("POST", path, `{"address":"192.0.2.1","minutes":60}`, 200, `"manual":true`)), &out); err != nil || len(out.Bans) != 1 {
		t.Fatal(err, out.Bans)
	}
	is("DELETE", path+"/none", "", 404, "over already")
	is("DELETE", path+"/"+out.Bans[0].ID, "", 200, `"bans":[]`)
	is("DELETE", path+"/"+out.Bans[0].ID, "", 404, "over already")
	var audited, named int
	if err := rig.orch.DB().QueryRow(`SELECT COUNT(*), COALESCE(SUM(metadata LIKE '%192.0.2%'), 0) FROM audit_logs WHERE action IN ('ban_fugu_address', 'lift_fugu_ban')`).Scan(&audited, &named); err != nil || audited != 2 || named != 0 {
		t.Errorf("%d audited, %d with the address, %v", audited, named, err)
	}
}

func TestTestingTheProtection(t *testing.T) {
	rig := newAlertRig(t)
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('pb', 'pb', 'pb')`)
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, image, status) VALUES ('sb', 'pb', 'n1', 'web', 'web', 'web', 'running')`)
	rig.exec(`INSERT INTO service_domains (id, service_id, domain) VALUES ('d', 'sb', 'shop.nip.io')`)
	is := func(id string, code int, want string) {
		t.Helper()
		if rec := rig.request("POST", "/services/"+id+"/fugu/test", ""); rec.Code != code || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s = %d %s", id, rec.Code, rec.Body)
		}
	}
	is("none", 404, "")
	is("sb", 409, "Fugu is off")
	rig.exec(`INSERT INTO node_fugu (node_id) VALUES ('n1')`)
	rig.exec(`INSERT INTO service_fugu (service_id, settings) VALUES ('sb', '{"mode":"block","profile":"standard"}')`)
	is("sb", 502, "") // the node is not there

	// An agent from before the test.
	rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, image, status) VALUES ('sc', 'pb', 'n1', 'api', 'api', 'api', 'running')`)
	rig.exec(`INSERT INTO service_fugu (service_id, settings) VALUES ('sc', '{"mode":"block","profile":"standard"}')`)
	tasks := make(chan *takov1.MasterTask, 1)
	session := rig.orch.RegisterAgentSession("n1", tasks)
	t.Cleanup(func() { rig.orch.UnregisterAgentSession("n1") })
	go func() {
		for task := range tasks {
			if action := task.GetContainerAction(); action != nil {
				session.HandleResult(&takov1.AgentTaskResult{TaskId: task.GetTaskId(), Result: &takov1.AgentTaskResult_ContainerActionResult{
					ContainerActionResult: &takov1.ContainerActionResponse{Message: "unsupported action: " + action.GetAction()},
				}})
			}
		}
	}()
	is("sc", 409, "too old")
}

func TestRulesOfFugu(t *testing.T) {
	rig := newAlertRig(t)
	is := func(method, path, body string, code int, want string) string {
		t.Helper()
		rec := rig.request(method, "/fugu/"+path, body)
		if rec.Code != code || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s %s %s = %d %s", method, path, body, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	rule := func(action, network, more string) string {
		return fmt.Sprintf(`{"name":"A network","action":%q,"any":[[{"field":"ip","is":"in","value":%q}]]%s}`, action, network, more)
	}
	is("GET", "rules", "", 200, "[]")
	// Requests of this test come from 192.0.2.1.
	is("POST", "rules", rule("deny", "192.0.2.0/24", ""), 400, "your own address, 192.0.2.1")
	for _, bad := range []string{`{`, `{}`, rule("deny", "198.51.100.0/33", ""), rule("deny", "198.51.100.0/24", `,"minutes":-1`), rule("deny", "198.51.100.0/24", `,"minutes":9000000000000000000`)} {
		is("POST", "rules", bad, 400, "")
	}
	is("POST", "rules", rule("allow", "192.0.2.1", ""), 200, `"value":"192.0.2.1/32"`)
	var list []orchestrator.FuguRule
	if err := json.Unmarshal([]byte(is("POST", "rules", rule("deny", "192.0.2.0/24", `,"minutes":60`), 200, `"until"`)), &list); err != nil || len(list) != 2 || !list[1].Enabled {
		t.Fatal(err, list)
	}
	is("PUT", "rules/none", rule("deny", "198.51.100.0/24", ""), 404, "gone already")
	order := func(from, to []string) string {
		body, _ := json.Marshal(map[string][]string{"from": from, "to": to})
		return string(body)
	}
	now, swapped := []string{list[0].ID, list[1].ID}, []string{list[1].ID, list[0].ID}
	is("PUT", "rules/order", `{`, 400, "")
	is("PUT", "rules/order", order(now, swapped), 400, "your own address, 192.0.2.1")
	is("PUT", "rules/order", order(swapped, now), 409, "changed in the meantime")
	is("PUT", "rules/order", order(now, now), 200, list[1].ID)
	is("PUT", "rules/"+list[1].ID, rule("deny", "192.0.2.0/24", `,"enabled":false`), 200, `"enabled":false`)
	is("DELETE", "rules/none", "", 404, "gone already")
	for _, r := range list {
		is("DELETE", "rules/"+r.ID, "", 200, "[")
	}
	is("GET", "rules", "", 200, "[]")

	var audited, named int
	if err := rig.orch.DB().QueryRow(`SELECT COUNT(*), COALESCE(SUM(metadata LIKE '%192.0.2%'), 0) FROM audit_logs WHERE action LIKE '%_fugu_rule'`).Scan(&audited, &named); err != nil || audited != 5 || named != 0 {
		t.Errorf("%d audited, %d with the address, %v", audited, named, err)
	}
}

func TestSharingBansOfFugu(t *testing.T) {
	rig := newAlertRig(t)
	is := func(method, path, body string, code int, want string) {
		t.Helper()
		rec := rig.request(method, "/fugu/shared-bans"+path, body)
		if rec.Code != code || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s %s %s = %d %s", method, path, body, rec.Code, rec.Body)
		}
	}
	is("GET", "", "", 200, `{"enabled":false,"except":[],"yourAddress":"192.0.2.1","bans":[]}`)
	is("PUT", "", `{"enabled":true}`, 400, "license of Tako Pro")
	rig.exec(`INSERT INTO cluster_settings (key, value) VALUES ('tako_pro_until', ?)`, fmt.Sprint(time.Now().Add(time.Hour).Unix()))
	for _, bad := range []string{`{`, `{"enabled":true,"except":["office"]}`} {
		is("PUT", "", bad, 400, "")
	}
	is("PUT", "", `{"enabled":true,"except":["192.0.2.1"," 192.0.2.1 ","2001:db8::5/48"]}`, 200, `{"enabled":true,"except":["192.0.2.1/32","2001:db8::/48"]`)

	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	now := time.Now().UnixMilli()
	for _, s := range []string{"shop", "blog", "docs"} {
		rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, image) VALUES (?1, 'p', 'n1', ?1, ?1, 'web')`, s)
		rig.exec(`INSERT INTO service_fugu (service_id, settings) VALUES (?, '{"mode":"block","profile":"standard","ban":"30m"}')`, s)
		if s != "docs" {
			rig.exec(`INSERT INTO fugu_bans (id, service_id, address, since, until) VALUES ('ban' || ?1, ?1, '203.0.113.7/32', ?2, ?3)`, s, now-1000, now+1_000_000)
		}
	}
	rig.exec(`INSERT INTO node_fugu (node_id) VALUES ('n1')`)
	is("GET", "", "", 200, `"from":[{"id":"blog","name":"blog","projectId":"p"},{"id":"shop","name":"shop","projectId":"p"}]`)
	if rec := rig.request("GET", "/services/docs/fugu", ""); !strings.Contains(rec.Body.String(), `"sharedFrom":[{"id":"blog"`) {
		t.Error(rec.Body)
	}
	is("DELETE", "/none", "", 404, "")
	is("DELETE", "/banshop", "", 200, `"bans":[]`)
	is("DELETE", "/banshop", "", 404, "")
	is("PUT", "", `{"enabled":false,"except":[]}`, 200, `"enabled":false`)

	var audited, named int
	if err := rig.orch.DB().QueryRow(`SELECT COUNT(*), COALESCE(SUM(metadata LIKE '%192.0.2%' OR metadata LIKE '%203.0%'), 0) FROM audit_logs WHERE action IN ('set_fugu_sharing', 'lift_shared_fugu_ban')`).Scan(&audited, &named); err != nil || audited != 3 || named != 0 {
		t.Errorf("%d audited, %d with an address, %v", audited, named, err)
	}
}

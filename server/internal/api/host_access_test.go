package api_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"gettako.dev/tako/internal/store/db"
)

const rootBind = `[{"type":"bind","source":"/","target":"/host"}]`
const rootCompose = `services:\n  web:\n    image: nginx\n    volumes: ['/:/host']`

func (r hubRig) createService(name, fields string, as []string) (int, string) {
	r.t.Helper()
	return r.call(http.MethodPost, "/api/v1/services",
		fmt.Sprintf(`{"projectId":"proj-hub","nodeId":"node-hub","name":%q,%s}`, name, fields), as...)
}

func (r hubRig) storedService(slug string) db.Service {
	r.t.Helper()
	all, err := r.orch.Queries().ListAllServices(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	for _, s := range all {
		if s.Slug == slug {
			return s
		}
	}
	return db.Service{}
}

// #416: a member with the root of the node in a container is root on that node.
func TestMemberCannotCreateAServiceWithHostAccess(t *testing.T) {
	r := newHubRig(t)
	r.gitService("seed", "https://github.com/acme/app")
	member := r.member()

	for name, fields := range map[string]string{
		"bind":       `"type":"image","image":"nginx","volumes":` + rootBind,
		"bind-case":  `"type":"image","image":"nginx","volumes":[{"type":" BIND ","source":"/srv","target":"/data"}]`,
		"stack":      `"type":"compose","composeFile":"` + rootCompose + `"`,
		"app-stack":  `"type":"app","image":"nginx","composeFile":"` + rootCompose + `"`,
		"db-stack":   `"type":"database","databaseType":"postgres","composeFile":"` + rootCompose + `"`,
		"repo-stack": `"type":"docker-compose","repository":"https://github.com/acme/stack"`,
	} {
		if code, body := r.createService(name, fields, member); code != http.StatusForbidden || !strings.Contains(body, "admin") {
			t.Errorf("%s as a member = %d %s, want 403 that names the role", name, code, body)
		}
		if r.storedService(name).ID != "" {
			t.Errorf("%s was stored", name)
		}
	}

	if code, body := r.createService("plain", `"type":"image","image":"nginx","volumes":[{"source":"data","target":"/data"}]`, member); code != http.StatusCreated {
		t.Errorf("a named volume as a member = %d %s, want 201", code, body)
	}
	if code, body := r.createService("admin-bind", `"type":"image","image":"nginx","volumes":`+rootBind, nil); code != http.StatusCreated {
		t.Errorf("a bind mount as an admin = %d %s, want 201", code, body)
	}
	if code, body := r.createService("admin-stack", `"type":"compose","composeFile":"`+rootCompose+`"`, nil); code != http.StatusCreated {
		t.Errorf("a stack as an admin = %d %s, want 201", code, body)
	}
}

func TestMemberCannotGiveAServiceHostAccess(t *testing.T) {
	r := newHubRig(t)
	r.gitService("app", "https://github.com/acme/app")
	member := r.member()

	for _, body := range []string{`{"volumes":` + rootBind + `}`, `{"composeFile":"` + rootCompose + `"}`} {
		if code, answer := r.call(http.MethodPatch, "/api/v1/services/app", body, member...); code != http.StatusForbidden {
			t.Errorf("PATCH %s as a member = %d %s, want 403", body, code, answer)
		}
	}
	if srv := r.storedService("app"); strings.Contains(srv.Volumes, "bind") || srv.ComposeFile != "" {
		t.Errorf("stored volumes %q, compose %q", srv.Volumes, srv.ComposeFile)
	}
	if code, body := r.call(http.MethodPatch, "/api/v1/services/app", `{"branch":"next","volumes":[{"source":"data","target":"/data"}],"envVars":[{"key":"A","value":"1"}]}`, member...); code != http.StatusOK {
		t.Errorf("an ordinary change as a member = %d %s, want 200", code, body)
	}
}

// Whoever chooses what runs in a container with the root of the node has that root.
func TestMemberCannotChangeWhatRunsWithHostAccess(t *testing.T) {
	r := newHubRig(t)
	r.gitService("seed", "https://github.com/acme/app")
	member := r.member()
	r.createService("bound", `"type":"image","image":"nginx","volumes":`+rootBind, nil)
	r.createService("stack", `"type":"compose","composeFile":"services:\n  web:\n    image: nginx\n    volumes: ['${DATA}:/data']"`, nil)

	for _, slug := range []string{"bound", "stack"} {
		srv := r.storedService(slug)
		path := "/api/v1/services/" + srv.ID
		for _, req := range []struct{ method, path, body string }{
			{http.MethodPatch, path, `{"image":"evil"}`},
			{http.MethodPatch, path, `{"repository":"https://github.com/evil/app"}`},
			{http.MethodPatch, path, `{"branch":"evil"}`},
			{http.MethodPatch, path, `{"commitHash":"bad"}`},
			{http.MethodPatch, path, `{"dockerfile":"FROM evil"}`},
			{http.MethodPatch, path, `{"buildCommand":"evil"}`},
			{http.MethodPatch, path, `{"volumes":[]}`},
			{http.MethodPatch, path, `{"nodeId":"other"}`},
			{http.MethodPatch, path, `{"envVars":[{"key":"DATA","value":"/"}]}`},
			{http.MethodPut, path + "/env", `[{"key":"DATA","value":"/"}]`},
			{http.MethodPost, path + "/deploy", `{"commitHash":"bad"}`},
			{http.MethodPost, path + "/deploy", `{"branch":"evil"}`},
			{http.MethodPost, path + "/crons", `{"name":"x","schedule":"* * * * *","command":"id"}`},
		} {
			if slug == "stack" && req.body == `{"volumes":[]}` {
				continue // it has none, so nothing changes
			}
			if code, body := r.call(req.method, req.path, req.body, member...); code != http.StatusForbidden {
				t.Errorf("%s: %s %s as a member = %d %s, want 403", slug, req.method, req.body, code, body)
			}
		}
		if now := r.storedService(slug); now.Image != srv.Image || now.Repository != srv.Repository || now.Volumes != srv.Volumes || now.CommitHash != srv.CommitHash {
			t.Errorf("%s changed: %+v", slug, now)
		}

		code, cron := r.call(http.MethodPost, path+"/crons", `{"name":"x","schedule":"* * * * *","command":"true"}`)
		if code != http.StatusCreated {
			t.Fatalf("a cron as an admin = %d %s", code, cron)
		}
		jobs, err := r.orch.Queries().ListCronJobsByService(context.Background(), srv.ID)
		if err != nil || len(jobs) != 1 {
			t.Fatalf("crons = %v, %v", jobs, err)
		}
		// Through the path of a service without host access, too.
		for _, id := range []string{srv.ID, "seed"} {
			if code, body := r.call(http.MethodPatch, "/api/v1/services/"+id+"/crons/"+jobs[0].ID, `{"command":"id"}`, member...); code != http.StatusForbidden {
				t.Errorf("%s: change a cron as a member = %d %s, want 403", slug, code, body)
			}
		}

		// Settings that do not decide what runs stay open, also next to unchanged ones.
		if code, body := r.call(http.MethodPatch, path, fmt.Sprintf(`{"name":"renamed %s","image":%q}`, slug, srv.Image), member...); code != http.StatusOK {
			t.Errorf("%s: rename as a member = %d %s, want 200", slug, code, body)
		}
	}
	bound := r.storedService("bound")
	if code, body := r.call(http.MethodPatch, "/api/v1/services/"+bound.ID, `{"volumes":`+rootBind+`}`, member...); code != http.StatusOK {
		t.Errorf("the same volumes again as a member = %d %s, want 200", code, body)
	}
}

// #461: a named volume was checked for its shape only, so a member could mount the data of any other
// service, to read, change or delete it.
func TestMemberCannotMountTheVolumeOfAnotherService(t *testing.T) {
	r := newHubRig(t)
	r.gitService("seed", "https://github.com/acme/app")
	member := r.member()
	if _, err := r.orch.Queries().CreateNode(context.Background(), db.CreateNodeParams{ID: "node-two", Name: "two", Role: "worker", Status: "online"}); err != nil {
		t.Fatal(err)
	}
	mount := func(source string) string { return `"volumes":[{"source":"` + source + `","target":"/data"}]` }
	image := func(source string) string { return `"type":"image","image":"nginx",` + mount(source) }
	for name, fields := range map[string]string{"shop": `"type":"database","databaseType":"postgres"`, "files": image("uploads"), "shared": image("uploads")} {
		if code, body := r.createService(name, fields, nil); code != http.StatusCreated {
			t.Fatalf("%s as an admin = %d %s", name, code, body)
		}
	}

	// The data of a database, of one that was deleted, of a stack, and a volume another service mounts.
	for _, source := range []string{"tako-data-shop", "tako-data-gone", "tako-app-stack_pgdata", "uploads"} {
		if code, body := r.createService("thief", image(source), member); code != http.StatusForbidden || !strings.Contains(body, source) {
			t.Errorf("%s in a new service of a member = %d %s, want 403 that names it", source, code, body)
		}
		if code, body := r.call(http.MethodPatch, "/api/v1/services/seed", `{`+mount(source)+`}`, member...); code != http.StatusForbidden {
			t.Errorf("%s in an existing service = %d %s, want 403", source, code, body)
		}
	}
	if r.storedService("thief").ID != "" || strings.Contains(r.storedService("seed").Volumes, "data") {
		t.Error("a refused mount was stored")
	}

	// Whoever chooses what runs beside the volume has its data.
	shared := "/api/v1/services/" + r.storedService("shared").ID
	for _, req := range []struct{ method, path, body string }{
		{http.MethodPatch, shared, `{"image":"evil"}`},
		{http.MethodPut, shared + "/env", `[{"key":"A","value":"1"}]`},
		{http.MethodPost, shared + "/crons", `{"name":"x","schedule":"* * * * *","command":"id"}`},
		{http.MethodPost, shared + "/deploy", `{"branch":"evil"}`},
	} {
		if code, body := r.call(req.method, req.path, req.body, member...); code != http.StatusForbidden {
			t.Errorf("%s %s as a member = %d %s, want 403", req.method, req.body, code, body)
		}
	}
	if code, body := r.call(http.MethodPatch, shared, `{"name":"renamed",`+mount("uploads")+`}`, member...); code != http.StatusOK {
		t.Errorf("rename with the same volumes = %d %s, want 200", code, body)
	}

	// Its own volume, and one of the same name on another node, which is another volume.
	if code, body := r.createService("mine", image("mine"), member); code != http.StatusCreated {
		t.Errorf("an own volume = %d %s, want 201", code, body)
	}
	if code, body := r.call(http.MethodPatch, "/api/v1/services/"+r.storedService("mine").ID, `{"image":"nginx:2",`+mount("mine2")+`}`, member...); code != http.StatusOK {
		t.Errorf("another own volume = %d %s, want 200", code, body)
	}
	if code, body := r.call(http.MethodPost, "/api/v1/services", `{"projectId":"proj-hub","nodeId":"node-two","name":"far",`+image("uploads")+`}`, member...); code != http.StatusCreated {
		t.Errorf("the same name on another node = %d %s, want 201", code, body)
	}
	if code, body := r.call(http.MethodPatch, "/api/v1/services/"+r.storedService("far").ID, `{"nodeId":"node-hub"}`, member...); code != http.StatusForbidden {
		t.Errorf("moving it to the node of the volume = %d %s, want 403", code, body)
	}
}

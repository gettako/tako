package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestServiceRateLimit(t *testing.T) {
	rig := newSnapshotRig(t)
	id := rig.service("").ID
	if _, err := rig.orch.DB().Exec("UPDATE services SET type = 'image', image = 'nginx:1', status = 'healthy'"); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	refuse, lastSync := "", ""
	rig.agent(func(task *takov1.MasterTask) *takov1.AgentTaskResult {
		mu.Lock()
		defer mu.Unlock()
		a := task.GetContainerAction().GetAction()
		if refuse != "" && strings.HasPrefix(a, refuse) {
			return actionResult(false, "unsupported action: "+a)
		}
		if p, ok := strings.CutPrefix(a, "sync-routes:"); ok {
			lastSync = p
		}
		return actionResult(true, "")
	})
	refusing := func(prefix string) {
		mu.Lock()
		defer mu.Unlock()
		refuse = prefix
	}
	path := "/api/v1/services/" + id + "/rate-limit"
	want := func(limit string) {
		t.Helper()
		if code, got := rig.request(http.MethodGet, path, ""); code != http.StatusOK || strings.TrimSpace(got) != limit {
			t.Fatalf("stored: %d %s, want %s", code, got, limit)
		}
	}
	const off, on = `{"average":0,"burst":0}`, `{"average":50,"burst":100}`
	want(off)

	for _, bad := range []string{`{"average":-1,"burst":5}`, `{"average":0,"burst":5}`, `{"average":5,"burst":0}`, `{"average":5}`, `{"average":100001,"burst":5}`, `{"average":"5"}`, `x`} {
		if code, answer := rig.request(http.MethodPut, path, bad); code != http.StatusBadRequest {
			t.Errorf("%s = %d %s", bad, code, answer)
		}
	}
	// An agent that would ignore the limit, and one that cannot write the route.
	for prefix, says := range map[string]string{"rate-limit-probe": "too old", "sync-routes:": "Nothing was changed"} {
		refusing(prefix)
		if code, answer := rig.request(http.MethodPut, path, on); code != http.StatusBadGateway || !strings.Contains(answer, says) {
			t.Errorf("%s refused: %d %s", prefix, code, answer)
		}
		want(off)
	}
	refusing("")
	for _, limit := range []string{on, off} {
		if code, answer := rig.request(http.MethodPut, path, limit); code != http.StatusOK {
			t.Fatalf("%s = %d %s", limit, code, answer)
		}
		want(limit)
		mu.Lock()
		var sent struct {
			RateLimit json.RawMessage `json:"rateLimit"`
		}
		_ = json.Unmarshal([]byte(lastSync), &sent)
		mu.Unlock()
		if limit == on && string(sent.RateLimit) != on || limit == off && sent.RateLimit != nil {
			t.Errorf("the node got %s for %s", sent.RateLimit, limit)
		}
	}
}

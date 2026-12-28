package orchestrator

import (
	"fmt"
	"testing"
	"time"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

func TestTheTimesOfChecks(t *testing.T) {
	r := newFuguRig(t)
	r.install("a")
	now := time.Now().UTC()
	log := func(ago time.Duration, service, times string) {
		t.Helper()
		line := fmt.Sprintf(`{"ts":%q,"action":"checks","service":%q,"took_ms":%s}`, now.Add(-ago).Format(time.RFC3339Nano), service, times)
		if _, err := r.orch.Heartbeat(t.Context(), &takov1.HeartbeatRequest{NodeId: "a", FuguStatus: "running", FuguLog: [][]byte{[]byte(line)}}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(service string, want FuguChecks) {
		t.Helper()
		if got := r.orch.FuguCheckTimes("a", service); got == nil || *got != want {
			t.Errorf("%s: %+v, want %+v", service, got, want)
		}
	}
	if got := r.orch.FuguCheckTimes("a", "web"); got != nil {
		t.Errorf("before any: %+v", got)
	}
	log(61*time.Minute, "web", `[[250,1000]]`) // too old
	log(5*time.Minute, "web", `[[1,49],[5,45]]`)
	log(5*time.Minute, "web", `[[1,49],[5,45]]`) // a line may come twice
	log(4*time.Minute, "web", `[[5,1],[100,5]]`)
	log(4*time.Minute, "other", `[[20,1]]`)
	check("web", FuguChecks{Count: 100, P50Ms: 5, P95Ms: 5})
	log(3*time.Minute, "web", `[[100,1]]`)
	check("web", FuguChecks{Count: 101, P50Ms: 5, P95Ms: 100})
	check("other", FuguChecks{Count: 1, P50Ms: 20, P95Ms: 20})
	if n := r.str(`SELECT COUNT(*) FROM fugu_events`); n != "0" {
		t.Errorf("%s of them are events", n)
	}
}

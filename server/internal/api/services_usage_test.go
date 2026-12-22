package api

import (
	"encoding/json"
	"net/http"
	"testing"

	takov1 "gettako.dev/tako/proto/gen/go/tako/v1"
)

// #246: Docker reports the memory of the host as the limit of a container without one.
func TestServiceMemoryLimitIsNotMoreThanItsNodeHas(t *testing.T) {
	rig := newAlertRig(t) // n1 has 1000 MB
	rig.exec(`INSERT INTO projects (id, name, slug) VALUES ('p', 'P', 'p')`)
	var samples []*takov1.ContainerTelemetry
	for id, limit := range map[string]int64{"open": 1000, "capped": 256} {
		rig.exec(`INSERT INTO services (id, project_id, node_id, name, slug, status) VALUES (?1, 'p', 'n1', ?1, ?1, 'healthy')`, id)
		for _, n := range []string{"1", "2", "3"} {
			samples = append(samples, &takov1.ContainerTelemetry{ServiceId: id, Name: id + n, State: "running", MemoryUsedMb: 100, MemoryLimitMb: limit})
		}
	}
	if _, err := rig.orch.Heartbeat(t.Context(), &takov1.HeartbeatRequest{NodeId: "n1", MemoryUsedMb: 500, Containers: samples}); err != nil {
		t.Fatal(err)
	}
	var all []ServiceResponse
	if err := json.Unmarshal(rig.request(http.MethodGet, "/services", "").Body.Bytes(), &all); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int64{"open": 1000, "capped": 768} {
		var one ServiceResponse
		if err := json.Unmarshal(rig.request(http.MethodGet, "/services/"+id, "").Body.Bytes(), &one); err != nil {
			t.Fatal(err)
		}
		for _, s := range append(all, one) {
			if s.ID == id && (s.Usage == nil || s.Usage.MemoryLimitMB != want || s.Usage.MemoryUsedMB != 300) {
				t.Errorf("usage of %s = %+v, want a limit of %d MB", id, s.Usage, want)
			}
		}
	}
}

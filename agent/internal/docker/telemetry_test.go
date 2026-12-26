package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/client"
)

// Docker's default stats call waits for a second CPU sample, about 2s. Containers must be sampled
// with one-shot, or they drop out of the telemetry whenever that wait passes the timeout (#171).
func TestTelemetryReportsEveryContainerWhenTwoSampleStatsAreSlow(t *testing.T) {
	const n = 6
	var cpuTotal uint64 = 30e9
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			var list []map[string]any
			for i := range n {
				list = append(list, map[string]any{
					"Id": fmt.Sprintf("c%d", i), "Names": []string{fmt.Sprintf("/tako-app-shop-web-%d", i)},
					"Labels": map[string]string{"com.docker.compose.project": "tako-app-shop"}, "State": "running",
				})
			}
			for _, name := range []string{"/tako-fugu", "/tako-fugu-crowdsec", "/someone-else"} {
				list = append(list, map[string]any{"Id": name[1:], "Names": []string{name}, "State": "running"})
			}
			_ = json.NewEncoder(w).Encode(list)
		case strings.HasSuffix(r.URL.Path, "/stats"):
			if r.URL.Query().Get("one-shot") != "1" {
				select {
				case <-r.Context().Done():
				case <-time.After(3 * time.Second):
				}
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cpu_stats":    map[string]any{"cpu_usage": map[string]any{"total_usage": cpuTotal}, "online_cpus": 4},
				"memory_stats": map[string]any{"usage": 64 << 20, "limit": 512 << 20},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"RestartCount": 2,
				"State":        map[string]any{"StartedAt": time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano)},
			})
		}
	}))
	defer srv.Close()
	cli, err := client.NewClientWithOpts(client.WithHost(strings.Replace(srv.URL, "http", "tcp", 1)), client.WithVersion("1.43"))
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{cli: cli, prevMetrics: make(map[string]containerMetricSample)}

	got, err := c.CollectContainersTelemetry(context.Background())
	if err != nil || len(got) != n+2 { // Fugu and its CrowdSec too
		t.Fatalf("got %d containers, err %v; want %d", len(got), err, n+2)
	}
	for _, item := range got {
		// 30s of CPU over 60s of uptime is half a core, whatever the host's core count.
		if item.CpuPercent < 49 || item.CpuPercent > 51 || item.MemoryUsedMb != 64 || item.RestartCount != 2 {
			t.Fatalf("unexpected sample: %+v", item)
		}
	}

	// The next sample is measured against the previous one.
	for id, prev := range c.prevMetrics {
		prev.recordedAt = time.Now().Add(-10 * time.Second)
		c.prevMetrics[id] = prev
	}
	cpuTotal += 20e9
	got, _ = c.CollectContainersTelemetry(context.Background())
	if len(got) != n+2 || got[0].CpuPercent < 199 || got[0].CpuPercent > 201 {
		t.Fatalf("20s of CPU over 10s should read 200%%, got %d samples: %+v", len(got), got)
	}
}

package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"

	"gettako.dev/tako/internal/orchestrator"
	"gettako.dev/tako/internal/store/db"
)

// Time range identifiers for telemetry queries.
const (
	TimeRange15m = "15m"
	TimeRange1h  = "1h"
	TimeRange6h  = "6h"
	TimeRange24h = "24h"
	TimeRange7d  = "7d"
)

// RangeToSeconds maps standard UI time range filters to negative seconds strings for SQLite datetime queries.
func RangeToSeconds(timeRange string) string {
	switch timeRange {
	case TimeRange15m:
		return "-900"
	case TimeRange6h:
		return "-21600"
	case TimeRange24h:
		return "-86400"
	case TimeRange7d:
		return "-604800"
	case TimeRange1h:
		fallthrough
	default:
		return "-3600"
	}
}

// RangeToStepConfig maps time range to sample count and time interval for service telemetry buckets.
func RangeToStepConfig(timeRange string) (count int, step time.Duration) {
	switch timeRange {
	case TimeRange15m:
		return 180, time.Second * 5
	case TimeRange6h:
		return 120, time.Minute * 3
	case TimeRange24h:
		return 144, time.Minute * 10
	case TimeRange7d:
		return 168, time.Hour * 1
	case TimeRange1h:
		fallthrough
	default:
		return 120, time.Second * 30
	}
}

// MetricPointResponse formats aggregated time-series telemetry for console dashboard graphs.
type MetricPointResponse struct {
	Timestamp     string  `json:"timestamp"`
	CPU           float64 `json:"cpu"`
	Memory        int64   `json:"memory"`
	MemoryPercent int64   `json:"memoryPercent,omitempty"`
	NetworkRx     float64 `json:"networkRx"`
	NetworkTx     float64 `json:"networkTx"`
	Disk          int64   `json:"disk"`
	DiskPercent   int64   `json:"diskPercent,omitempty"`
	DiskRead      int64   `json:"diskRead,omitempty"`
	DiskWrite     int64   `json:"diskWrite,omitempty"`
	SwapUsedMb    int64   `json:"swapUsedMb,omitempty"`
	SwapTotalMb   int64   `json:"swapTotalMb,omitempty"`
}

func registerMetricsRoutes(r chi.Router, orch *orchestrator.Orchestrator) {
	r.Route("/metrics", func(r chi.Router) {
		r.Get("/", func(w http.ResponseWriter, r *http.Request) {
			nodeID := r.URL.Query().Get("nodeId")
			timeRange := r.URL.Query().Get("range")
			if timeRange == "" {
				timeRange = "1h"
			}

			if !slices.Contains([]string{TimeRange15m, TimeRange1h, TimeRange6h, TimeRange24h, TimeRange7d}, timeRange) {
				RespondError(w, http.StatusBadRequest, "unknown range: use 15m, 1h, 6h, 24h or 7d")
				return
			}
			rangeSeconds := RangeToSeconds(timeRange)

			var points []MetricPointResponse

			// Cluster-wide metrics
			if nodeID == "" || nodeID == "cluster" {
				clusterPoints, err := orch.Queries().ListClusterMetrics(r.Context(), sql.NullString{String: rangeSeconds, Valid: true})
				if err != nil {
					RespondError(w, http.StatusInternalServerError, "could not read the metrics: "+err.Error())
					return
				}
				if len(clusterPoints) > 0 {
					for _, cp := range clusterPoints {
						cpu := float64(0)
						if cp.AvgCpuPercent.Valid {
							cpu = math.Round(cp.AvgCpuPercent.Float64*10) / 10
						}

						memPct := int64(0)
						if cp.TotalMemoryTotalMb.Valid && cp.TotalMemoryTotalMb.Float64 > 0 && cp.TotalMemoryUsedMb.Valid {
							memPct = int64(math.Round((cp.TotalMemoryUsedMb.Float64 / cp.TotalMemoryTotalMb.Float64) * 100))
						}

						diskPct := int64(0)
						if cp.TotalDiskTotalGb.Valid && cp.TotalDiskTotalGb.Float64 > 0 && cp.TotalDiskUsedGb.Valid {
							diskPct = int64(math.Round((cp.TotalDiskUsedGb.Float64 / cp.TotalDiskTotalGb.Float64) * 100))
						}

						rx := float64(0)
						if cp.TotalNetworkRxKbps.Valid {
							rx = math.Round(cp.TotalNetworkRxKbps.Float64*10) / 10
						}

						tx := float64(0)
						if cp.TotalNetworkTxKbps.Valid {
							tx = math.Round(cp.TotalNetworkTxKbps.Float64*10) / 10
						}

						points = append(points, MetricPointResponse{
							Timestamp:     cp.RecordedAt,
							CPU:           cpu,
							Memory:        int64(cp.TotalMemoryUsedMb.Float64),
							MemoryPercent: memPct,
							NetworkRx:     rx,
							NetworkTx:     tx,
							Disk:          int64(cp.TotalDiskUsedGb.Float64),
							DiskPercent:   diskPct,
						})
					}
				}

				// If no historical points in table yet, generate current snapshot point from online nodes
				if len(points) == 0 {
					nodes, err := orch.Queries().ListNodes(r.Context())
					if err != nil {
						RespondError(w, http.StatusInternalServerError, "could not read the nodes: "+err.Error())
						return
					}
					if len(nodes) > 0 {
						var sumCPU float64
						var sumMemUsed, sumMemTotal int64
						var sumDiskUsed, sumDiskTotal float64
						var sumRx, sumTx float64
						var onlineCount int

						for _, n := range nodes {
							if n.Status == "online" {
								onlineCount++
								sumCPU += n.CpuPercent
								sumMemUsed += n.MemoryUsedMb
								sumMemTotal += n.MemoryTotalMb
								sumDiskUsed += n.DiskUsedGb
								sumDiskTotal += n.DiskTotalGb
								sumRx += n.NetworkRxKbps
								sumTx += n.NetworkTxKbps
							}
						}

						if onlineCount > 0 {
							memPct := int64(0)
							if sumMemTotal > 0 {
								memPct = int64(math.Round(float64(sumMemUsed) / float64(sumMemTotal) * 100))
							}
							diskPct := int64(0)
							if sumDiskTotal > 0 {
								diskPct = int64(math.Round(sumDiskUsed / sumDiskTotal * 100))
							}
							points = append(points, MetricPointResponse{
								Timestamp:     time.Now().UTC().Format(time.RFC3339),
								CPU:           math.Round(sumCPU/float64(onlineCount)*10) / 10,
								Memory:        sumMemUsed,
								MemoryPercent: memPct,
								NetworkRx:     math.Round(sumRx*10) / 10,
								NetworkTx:     math.Round(sumTx*10) / 10,
								Disk:          int64(sumDiskUsed),
								DiskPercent:   diskPct,
							})
						}
					}
				}
			} else {
				// Single node metrics
				dbPoints, err := orch.Queries().ListNodeMetrics(r.Context(), db.ListNodeMetricsParams{
					NodeID:  nodeID,
					Column2: sql.NullString{String: rangeSeconds, Valid: true},
				})
				if err != nil {
					RespondError(w, http.StatusInternalServerError, "could not read the metrics: "+err.Error())
					return
				}
				if len(dbPoints) > 0 {
					for _, p := range dbPoints {
						memPct := int64(0)
						if p.MemoryTotalMb > 0 {
							memPct = int64(math.Round(float64(p.MemoryUsedMb) / float64(p.MemoryTotalMb) * 100))
						}
						diskPct := int64(0)
						if p.DiskTotalGb > 0 {
							diskPct = int64(math.Round(float64(p.DiskUsedGb) / float64(p.DiskTotalGb) * 100))
						}

						points = append(points, MetricPointResponse{
							Timestamp:     p.RecordedAt.Format(time.RFC3339),
							CPU:           math.Round(p.CpuPercent*10) / 10,
							Memory:        p.MemoryUsedMb,
							MemoryPercent: memPct,
							NetworkRx:     math.Round(p.NetworkRxKbps*10) / 10,
							NetworkTx:     math.Round(p.NetworkTxKbps*10) / 10,
							Disk:          p.DiskUsedGb,
							DiskPercent:   diskPct,
						})
					}
				} else {
					// Fallback to node current usage
					node, err := orch.Queries().GetNodeByID(r.Context(), nodeID)
					if err != nil && !errors.Is(err, sql.ErrNoRows) {
						RespondError(w, http.StatusInternalServerError, "could not read the node: "+err.Error())
						return
					}
					if err == nil && node.Status == "online" {
						memPct := int64(0)
						if node.MemoryTotalMb > 0 {
							memPct = int64(math.Round(float64(node.MemoryUsedMb) / float64(node.MemoryTotalMb) * 100))
						}
						diskPct := int64(0)
						if node.DiskTotalGb > 0 {
							diskPct = int64(math.Round(node.DiskUsedGb / node.DiskTotalGb * 100))
						}
						points = append(points, MetricPointResponse{
							Timestamp:     time.Now().UTC().Format(time.RFC3339),
							CPU:           math.Round(node.CpuPercent*10) / 10,
							Memory:        node.MemoryUsedMb,
							MemoryPercent: memPct,
							NetworkRx:     math.Round(node.NetworkRxKbps*10) / 10,
							NetworkTx:     math.Round(node.NetworkTxKbps*10) / 10,
							Disk:          int64(node.DiskUsedGb),
							DiskPercent:   diskPct,
						})
					}
				}
			}

			if points == nil {
				points = []MetricPointResponse{}
			}

			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(points)
		})
	})
}

// bucketTelemetry keeps the samples inside the last count*step, at most one per step (the latest
// in each), in time order and with their own timestamps. Nothing is invented for gaps.
func bucketTelemetry(hist []orchestrator.ServiceTelemetryPoint, now time.Time, count int, step time.Duration) []orchestrator.ServiceTelemetryPoint {
	from := now.Add(-time.Duration(count) * step)
	var out []orchestrator.ServiceTelemetryPoint
	lastBucket := int64(-1)
	for _, pt := range hist {
		if pt.Timestamp.Before(from) || pt.Timestamp.After(now.Add(time.Minute)) {
			continue
		}
		bucket := pt.Timestamp.Sub(from).Nanoseconds() / step.Nanoseconds()
		if bucket == lastBucket && len(out) > 0 {
			out[len(out)-1] = pt
			continue
		}
		lastBucket = bucket
		out = append(out, pt)
	}
	return out
}

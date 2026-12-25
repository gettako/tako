import { apiGet, apiPut } from "@/lib/api"
import type { RawNodeMetric } from "@/services/nodes.service"

export interface ClusterTelemetryPoint {
  time: string
  cpu: number
  memory: number
  memoryPercent?: number
  networkRx: number
  networkTx: number
  disk: number
  diskPercent?: number
}

export async function getClusterMetrics(
  range = "1h"
): Promise<ClusterTelemetryPoint[]> {
  const points = await apiGet<RawNodeMetric[]>(`/metrics?range=${range}`)
  if (!Array.isArray(points)) return []

  return points.map((p) => ({
    time: p.timestamp,
    cpu: Math.max(0, Math.min(100, Math.round((p.cpu ?? 0) * 10) / 10)),
    memory: p.memory ?? 0,
    memoryPercent: p.memoryPercent,
    networkRx: p.networkRx ?? 0,
    networkTx: p.networkTx ?? 0,
    disk: p.disk ?? 0,
    diskPercent: p.diskPercent,
  }))
}

export interface VisitorCountryStatus {
  available: boolean
  enabled: boolean
  attribution?: string
}

export function getVisitorCountryStatus(): Promise<VisitorCountryStatus> {
  return apiGet<VisitorCountryStatus>("/ingress/visitor-country")
}

/** Turns visitor countries on the Live map on or off. Admin only. */
export async function setVisitorCountry(enabled: boolean): Promise<void> {
  await apiPut(`/settings/live_map_settings`, {
    value: { visitorCountry: enabled },
  })
}

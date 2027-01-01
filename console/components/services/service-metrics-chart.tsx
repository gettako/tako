"use client"

import * as React from "react"

import {
  LineKey,
  MetricChart,
  useChartWidth,
} from "@/components/ui/metric-chart"
import { LoadError } from "@/components/ui/load-error"
import { useServiceMetrics } from "@/hooks/use-services"

// Two decimals: an idle container uses less than 0.1% CPU.
const round = (value: number) => Math.round(value * 100) / 100

function average(values: number[]): number {
  return round(values.reduce((sum, v) => sum + v, 0) / values.length)
}

/** CPU, memory and network side by side, so that a rise in one can be compared with the others. */
export function ServiceMetricsChart({
  serviceId,
  memoryLimitMb = 0,
}: {
  serviceId: string
  memoryLimitMb?: number
}) {
  const [hoverIndex, setHoverIndex] = React.useState<number | null>(null)
  const [measure, width] = useChartWidth()

  const metricsQuery = useServiceMetrics(serviceId)
  const points = React.useMemo(
    () =>
      (metricsQuery.data ?? []).map((p) => {
        const date = new Date(p.timestamp)
        return {
          time: Number.isNaN(date.getTime())
            ? p.timestamp
            : date.toTimeString().slice(0, 5),
          cpu: Math.max(0, round(p.cpu)),
          memory: Math.max(0, round(p.memory)),
          rx: Math.max(0, round(p.networkRx)),
          tx: Math.max(0, round(p.networkTx)),
        }
      }),
    [metricsQuery.data]
  )

  const cpu = points.map((p) => p.cpu)
  const memory = points.map((p) => p.memory)
  const rx = points.map((p) => p.rx)
  const tx = points.map((p) => p.tx)
  const hovered = hoverIndex === null ? undefined : points[hoverIndex]
  const shown = hovered ?? points[points.length - 1]
  const chart = {
    width,
    hoverIndex: hovered ? hoverIndex : null,
    onHover: setHoverIndex,
  }

  return (
    <section
      aria-labelledby="metrics-heading"
      className="tk-enter border border-border bg-card"
    >
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 border-b border-border px-4 py-2">
        <h2
          id="metrics-heading"
          className="text-sm font-medium text-foreground"
        >
          Resource Utilization Trend
        </h2>
        <span className="text-xs text-muted-foreground">Last 15 minutes</span>
      </div>

      {metricsQuery.isError && !metricsQuery.data ? (
        <div className="p-4">
          <LoadError what="metrics" query={metricsQuery} />
        </div>
      ) : !shown ? (
        <p className="px-4 py-12 text-center text-xs text-muted-foreground">
          {metricsQuery.isLoading
            ? "Loading metrics..."
            : "No metrics in the last 15 minutes."}
        </p>
      ) : (
        <div ref={measure} className="tk-metrics grid lg:grid-cols-3">
          <MetricChart
            {...chart}
            title="CPU"
            color="var(--tk-cpu)"
            value={`${shown.cpu}%`}
            note={
              hovered
                ? `at ${hovered.time}`
                : `peak ${Math.max(...cpu)}%, average ${average(cpu)}%`
            }
            lines={[cpu]}
            max={Math.max(20, Math.ceil(Math.max(...cpu) * 1.2))}
          />
          <MetricChart
            {...chart}
            title="Memory"
            color="var(--tk-memory)"
            value={`${shown.memory} MB`}
            note={
              hovered
                ? `at ${hovered.time}`
                : `peak ${Math.max(...memory)} MB, average ${average(memory)} MB`
            }
            lines={[memory]}
            max={Math.max(memoryLimitMb, 128, ...memory)}
          />
          <MetricChart
            {...chart}
            title="Network"
            color="var(--tk-network)"
            value={
              <>
                <LineKey color="var(--tk-network)" />
                in {shown.rx}
                <span className="ml-3">
                  <LineKey />
                  out {shown.tx} KB/s
                </span>
              </>
            }
            note={
              hovered
                ? `at ${hovered.time}`
                : `peak in ${Math.max(...rx)}, out ${Math.max(...tx)} KB/s`
            }
            lines={[rx, tx]}
            max={Math.ceil(Math.max(10, ...rx, ...tx) * 1.25)}
          />
        </div>
      )}
    </section>
  )
}

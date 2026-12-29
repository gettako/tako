"use client"

import * as React from "react"

import { LoadError } from "@/components/ui/load-error"
import {
  LineKey,
  MetricChart,
  useChartWidth,
} from "@/components/ui/metric-chart"
import { useNodeFuguUsage } from "@/hooks/use-fugu"
import { formatDateTime } from "@/lib/adapters"
import { formatMemory } from "@/lib/fugu"
import type { FuguNode, FuguUsage } from "@/services/fugu.service"

/** What Fugu and CrowdSec use now, and used in the last day. */
export function FuguUsageCharts({
  nodeId,
  now,
}: {
  nodeId: string
  now: FuguNode["usage"]
}) {
  const query = useNodeFuguUsage(nodeId)
  const [hoverIndex, setHoverIndex] = React.useState<number | null>(null)
  const [measure, width] = useChartWidth()
  const points = query.data ?? []
  const hovered = hoverIndex === null ? undefined : points[hoverIndex]
  if (!now.fugu && !now.crowdsec && points.length === 0) return null

  const shown: FuguNode["usage"] = hovered ?? now
  const chart = (
    title: string,
    color: string,
    format: (usage: FuguUsage) => string,
    read: (usage: FuguUsage) => number,
    least: number
  ) => {
    const lines = [
      points.map(({ fugu }) => read(fugu)),
      points.map(({ crowdsec }) => read(crowdsec)),
    ]
    const text = (usage?: FuguUsage) => (usage ? format(usage) : "Unknown")
    return (
      <MetricChart
        title={title}
        color={color}
        value={
          <span className="flex flex-wrap gap-x-3">
            <span>
              <LineKey color={color} />
              Fugu {text(shown.fugu)}
            </span>
            <span>
              <LineKey />
              CrowdSec {text(shown.crowdsec)}
            </span>
          </span>
        }
        note={
          hovered
            ? `at ${formatDateTime(hovered.at)}`
            : lines[0].length > 1
              ? "Last 24 hours"
              : "The chart starts in a few minutes"
        }
        lines={lines}
        max={Math.max(
          least,
          Math.ceil((Math.max(...lines.flat()) * 1.2) / 10) * 10
        )}
        width={width}
        hoverIndex={hovered ? hoverIndex : null}
        onHover={setHoverIndex}
      />
    )
  }

  return (
    <>
      <LoadError what="the charts" query={query} />
      <section
        ref={measure}
        aria-label="Usage"
        className="tk-metrics grid border border-border lg:grid-cols-2"
      >
        {chart(
          "CPU",
          "var(--tk-cpu)",
          (usage) => `${Math.round(usage.cpuPercent * 10) / 10}%`,
          (usage) => usage.cpuPercent,
          10
        )}
        {chart(
          "Memory",
          "var(--tk-memory)",
          (usage) => formatMemory(usage.memoryUsedMb),
          (usage) => usage.memoryUsedMb,
          100
        )}
      </section>
    </>
  )
}

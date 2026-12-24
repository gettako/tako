"use client"

import * as React from "react"
import { PulseIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { ClusterNode } from "@/types/platform"
import { useNodeMetrics } from "@/hooks/use-nodes"
import {
  CHART_HEIGHT,
  CHART_INNER_HEIGHT,
  CHART_PADDING,
  CHART_WIDTH,
  buildSmoothChartArea,
  buildSmoothChartLine,
  getChartCoordinates,
} from "@/lib/chart"
import { cn } from "@/lib/utils"

const TIME_RANGES = ["15m", "1h", "6h", "24h"] as const
export type TimeRange = (typeof TIME_RANGES)[number]

export function TimeRangePicker({
  value,
  onChange,
}: {
  value: TimeRange
  onChange: (range: TimeRange) => void
}) {
  return (
    <fieldset className="flex items-center" aria-label="Time range">
      {TIME_RANGES.map((range) => (
        <Button
          key={range}
          type="button"
          variant="ghost"
          size="xs"
          aria-pressed={range === value}
          onClick={() => onChange(range)}
          className={cn(
            "font-mono",
            range === value
              ? "font-semibold text-foreground"
              : "text-muted-foreground"
          )}
        >
          {range}
        </Button>
      ))}
    </fieldset>
  )
}

interface NodeMetricsChartsProps {
  node: ClusterNode
  range: TimeRange
}

interface NodeMetricPoint {
  time: string
  cpu: number
  ramGb: number
  ramPercent: number
  rxMb: number
  txMb: number
}

function ChartHeader({
  title,
  children,
}: {
  title: string
  children: React.ReactNode
}) {
  return (
    <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
      <h3 className="text-sm font-semibold text-foreground">{title}</h3>
      <span className="font-mono text-xs text-muted-foreground tabular-nums">
        {children}
      </span>
    </div>
  )
}

export function NodeMetricsCharts({ node, range }: NodeMetricsChartsProps) {
  const [points, setPoints] = React.useState<NodeMetricPoint[]>([])
  const [hoverIndex, setHoverIndex] = React.useState<number | null>(null)

  const { data: rawMetrics, isPending: isMetricsPending } = useNodeMetrics(
    node.id,
    range,
    (node.totalMemoryGb || 8) * 1024,
    true
  )

  // Sync metrics from TanStack Query hook
  React.useEffect(() => {
    if (rawMetrics && rawMetrics.length > 0) {
      const mapped: NodeMetricPoint[] = rawMetrics.map((p) => {
        const d = new Date(p.time)
        const timeStr = !isNaN(d.getTime())
          ? d.toTimeString().slice(0, 5)
          : p.time
        const ramGb = Number((p.memoryUsedMb / 1024).toFixed(1))
        return {
          time: timeStr,
          cpu: Math.max(0, Math.round(p.cpu * 10) / 10),
          ramGb,
          ramPercent: p.memoryPercent,
          rxMb: Math.max(0, Math.round((p.networkRxKbps / 1024) * 10) / 10),
          txMb: Math.max(0, Math.round((p.networkTxKbps / 1024) * 10) / 10),
        }
      })
      setPoints(mapped)
    } else {
      setPoints([])
    }
  }, [rawMetrics])

  // Chart layout sizing
  const cardWidth = CHART_WIDTH
  const innerCardWidth = Math.max(
    1,
    cardWidth - CHART_PADDING.left - CHART_PADDING.right
  )

  const activePoint =
    hoverIndex !== null && hoverIndex < points.length
      ? points[hoverIndex]
      : points[points.length - 1]

  const hovered = hoverIndex !== null ? activePoint : undefined

  // Derived CPU values
  const cpuValues = React.useMemo(() => points.map((p) => p.cpu), [points])
  const peakCpu = Math.max(...cpuValues, 1)
  const avgCpu =
    Math.round(
      (cpuValues.reduce((a, b) => a + b, 0) / Math.max(1, cpuValues.length)) *
        10
    ) / 10
  const cpuCoords = React.useMemo(
    () => getChartCoordinates(cpuValues, 0, Math.max(100, peakCpu), cardWidth),
    [cpuValues, peakCpu, cardWidth]
  )
  const cpuLine = React.useMemo(
    () => buildSmoothChartLine(cpuCoords, cardWidth),
    [cpuCoords, cardWidth]
  )
  const cpuArea = React.useMemo(
    () => buildSmoothChartArea(cpuCoords, cardWidth),
    [cpuCoords, cardWidth]
  )

  // Derived RAM values
  const ramValues = React.useMemo(() => points.map((p) => p.ramGb), [points])
  const peakRam = Math.max(...ramValues, 1)
  const maxMemGb = Math.max(node.totalMemoryGb, peakRam, 1)
  const ramCoords = React.useMemo(
    () => getChartCoordinates(ramValues, 0, maxMemGb, cardWidth),
    [ramValues, maxMemGb, cardWidth]
  )
  const ramLine = React.useMemo(
    () => buildSmoothChartLine(ramCoords, cardWidth),
    [ramCoords, cardWidth]
  )
  const ramArea = React.useMemo(
    () => buildSmoothChartArea(ramCoords, cardWidth),
    [ramCoords, cardWidth]
  )

  // Derived Network RX/TX values
  const rxValues = React.useMemo(() => points.map((p) => p.rxMb), [points])
  const txValues = React.useMemo(() => points.map((p) => p.txMb), [points])
  const peakNet = Math.max(...rxValues, ...txValues, 10)
  const rxCoords = React.useMemo(
    () => getChartCoordinates(rxValues, 0, peakNet * 1.15, cardWidth),
    [rxValues, peakNet, cardWidth]
  )
  const txCoords = React.useMemo(
    () => getChartCoordinates(txValues, 0, peakNet * 1.15, cardWidth),
    [txValues, peakNet, cardWidth]
  )
  const rxLine = React.useMemo(
    () => buildSmoothChartLine(rxCoords, cardWidth),
    [rxCoords, cardWidth]
  )
  const rxArea = React.useMemo(
    () => buildSmoothChartArea(rxCoords, cardWidth),
    [rxCoords, cardWidth]
  )
  const txLine = React.useMemo(
    () => buildSmoothChartLine(txCoords, cardWidth),
    [txCoords, cardWidth]
  )

  const activeIndex = hoverIndex !== null ? hoverIndex : points.length - 1

  if (points.length === 0) {
    return (
      <div className="flex h-64 flex-col items-center justify-center gap-2 border border-border bg-card text-center">
        <PulseIcon weight="duotone" className="size-5 text-muted-foreground" />
        <p className="text-xs font-medium text-foreground">
          {isMetricsPending ? "Loading node metrics…" : "No metric samples yet"}
        </p>
        <p className="max-w-xs text-xs text-muted-foreground">
          Charts fill in once this node reports metrics for the selected window.
        </p>
      </div>
    )
  }

  return (
    <div className="space-y-6">
      {/* 2-Column Responsive Charts Grid */}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        {/* 1. CPU Utilization Chart */}
        <div className="tk-enter flex flex-col border border-border bg-card p-4">
          <ChartHeader title="CPU">
            {hovered
              ? `${hovered.time}, ${hovered.cpu}%`
              : `peak ${Math.max(...cpuValues)}%, avg ${avgCpu}%`}
          </ChartHeader>
          <div className="relative mt-3 w-full">
            <svg
              viewBox={`0 0 ${cardWidth} ${CHART_HEIGHT}`}
              className="h-auto w-full overflow-hidden select-none"
              onMouseLeave={() => setHoverIndex(null)}
            >
              <defs>
                <linearGradient
                  id={`node-cpu-${node.id}`}
                  x1="0"
                  y1="0"
                  x2="0"
                  y2="1"
                >
                  <stop
                    offset="0%"
                    stopColor="var(--color-foreground)"
                    stopOpacity="0.28"
                  />
                  <stop
                    offset="100%"
                    stopColor="var(--color-foreground)"
                    stopOpacity="0.0"
                  />
                </linearGradient>
              </defs>

              {/* Grid Lines */}
              {[0, 0.5, 1].map((pct) => {
                const y = CHART_PADDING.top + CHART_INNER_HEIGHT * (1 - pct)
                const val = Math.round(pct * Math.max(100, peakCpu))
                return (
                  <g key={pct}>
                    <line
                      x1={CHART_PADDING.left}
                      y1={y}
                      x2={cardWidth - CHART_PADDING.right}
                      y2={y}
                      stroke="var(--color-border)"
                      strokeDasharray="3 3"
                      strokeOpacity="0.6"
                    />
                    <text
                      x={CHART_PADDING.left - 6}
                      y={y + 3}
                      textAnchor="end"
                      fill="var(--color-muted-foreground)"
                      fontSize="12"
                      fontFamily="var(--font-mono), monospace"
                    >
                      {val}%
                    </text>
                  </g>
                )
              })}

              {cpuArea && (
                <path d={cpuArea} fill={`url(#node-cpu-${node.id})`} />
              )}
              {cpuLine && (
                <path
                  d={cpuLine}
                  fill="none"
                  stroke="var(--color-foreground)"
                  strokeWidth="1.25"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              )}

              {/* Hover crosshair */}
              {hoverIndex !== null && cpuCoords[activeIndex] && (
                <g>
                  <line
                    x1={cpuCoords[activeIndex].x}
                    y1={CHART_PADDING.top}
                    x2={cpuCoords[activeIndex].x}
                    y2={CHART_PADDING.top + CHART_INNER_HEIGHT}
                    stroke="var(--color-foreground)"
                    strokeWidth="1"
                    strokeDasharray="2 2"
                    opacity="0.75"
                  />
                  <circle
                    cx={cpuCoords[activeIndex].x}
                    cy={cpuCoords[activeIndex].y}
                    r="3.5"
                    fill="var(--color-background)"
                    stroke="var(--color-foreground)"
                    strokeWidth="1.5"
                  />
                </g>
              )}

              {/* Hover columns */}
              {cpuCoords.map((c, idx) => {
                const colW = innerCardWidth / Math.max(1, cpuCoords.length)
                return (
                  <rect
                    key={idx}
                    x={Math.max(CHART_PADDING.left, c.x - colW / 2)}
                    y={CHART_PADDING.top}
                    width={colW}
                    height={CHART_INNER_HEIGHT}
                    fill="transparent"
                    className="cursor-crosshair"
                    onMouseEnter={() => setHoverIndex(idx)}
                  />
                )
              })}
            </svg>
          </div>
        </div>

        {/* 2. RAM Memory Allocation Chart */}
        <div className="tk-enter flex flex-col border border-border bg-card p-4">
          <ChartHeader title="Memory">
            {hovered
              ? `${hovered.time}, ${hovered.ramGb} GB`
              : `peak ${Math.max(...ramValues)} GB of ${node.totalMemoryGb} GB`}
          </ChartHeader>
          <div className="relative mt-3 w-full">
            <svg
              viewBox={`0 0 ${cardWidth} ${CHART_HEIGHT}`}
              className="h-auto w-full overflow-hidden select-none"
              onMouseLeave={() => setHoverIndex(null)}
            >
              <defs>
                <linearGradient
                  id={`node-ram-${node.id}`}
                  x1="0"
                  y1="0"
                  x2="0"
                  y2="1"
                >
                  <stop
                    offset="0%"
                    stopColor="var(--color-foreground)"
                    stopOpacity="0.28"
                  />
                  <stop
                    offset="100%"
                    stopColor="var(--color-foreground)"
                    stopOpacity="0.0"
                  />
                </linearGradient>
              </defs>

              {/* Grid Lines */}
              {[0, 0.5, 1].map((pct) => {
                const y = CHART_PADDING.top + CHART_INNER_HEIGHT * (1 - pct)
                const val = (pct * maxMemGb).toFixed(0)
                return (
                  <g key={pct}>
                    <line
                      x1={CHART_PADDING.left}
                      y1={y}
                      x2={cardWidth - CHART_PADDING.right}
                      y2={y}
                      stroke="var(--color-border)"
                      strokeDasharray="3 3"
                      strokeOpacity="0.6"
                    />
                    <text
                      x={CHART_PADDING.left - 6}
                      y={y + 3}
                      textAnchor="end"
                      fill="var(--color-muted-foreground)"
                      fontSize="12"
                      fontFamily="var(--font-mono), monospace"
                    >
                      {val}G
                    </text>
                  </g>
                )
              })}

              {ramArea && (
                <path d={ramArea} fill={`url(#node-ram-${node.id})`} />
              )}
              {ramLine && (
                <path
                  d={ramLine}
                  fill="none"
                  stroke="var(--color-foreground)"
                  strokeWidth="1.25"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              )}

              {/* Hover crosshair */}
              {hoverIndex !== null && ramCoords[activeIndex] && (
                <g>
                  <line
                    x1={ramCoords[activeIndex].x}
                    y1={CHART_PADDING.top}
                    x2={ramCoords[activeIndex].x}
                    y2={CHART_PADDING.top + CHART_INNER_HEIGHT}
                    stroke="var(--color-foreground)"
                    strokeWidth="1"
                    strokeDasharray="2 2"
                    opacity="0.75"
                  />
                  <circle
                    cx={ramCoords[activeIndex].x}
                    cy={ramCoords[activeIndex].y}
                    r="3.5"
                    fill="var(--color-background)"
                    stroke="var(--color-foreground)"
                    strokeWidth="1.5"
                  />
                </g>
              )}

              {/* Hover columns */}
              {ramCoords.map((c, idx) => {
                const colW = innerCardWidth / Math.max(1, ramCoords.length)
                return (
                  <rect
                    key={idx}
                    x={Math.max(CHART_PADDING.left, c.x - colW / 2)}
                    y={CHART_PADDING.top}
                    width={colW}
                    height={CHART_INNER_HEIGHT}
                    fill="transparent"
                    className="cursor-crosshair"
                    onMouseEnter={() => setHoverIndex(idx)}
                  />
                )
              })}
            </svg>
          </div>
        </div>

        {/* 3. Network Throughput (I/O) Chart */}
        <div className="tk-enter flex flex-col border border-border bg-card p-4">
          <ChartHeader title="Network">
            {hovered && `${hovered.time}, `}
            <span className="text-foreground">in {activePoint?.rxMb ?? 0}</span>
            , out {activePoint?.txMb ?? 0} MB/s
          </ChartHeader>
          <div className="relative mt-3 w-full">
            <svg
              viewBox={`0 0 ${cardWidth} ${CHART_HEIGHT}`}
              className="h-auto w-full overflow-hidden select-none"
              onMouseLeave={() => setHoverIndex(null)}
            >
              <defs>
                <linearGradient
                  id={`node-net-${node.id}`}
                  x1="0"
                  y1="0"
                  x2="0"
                  y2="1"
                >
                  <stop
                    offset="0%"
                    stopColor="var(--color-foreground)"
                    stopOpacity="0.2"
                  />
                  <stop
                    offset="100%"
                    stopColor="var(--color-foreground)"
                    stopOpacity="0.0"
                  />
                </linearGradient>
              </defs>

              {/* Grid Lines */}
              {[0, 0.5, 1].map((pct) => {
                const y = CHART_PADDING.top + CHART_INNER_HEIGHT * (1 - pct)
                const val = (pct * peakNet * 1.15).toFixed(0)
                return (
                  <g key={pct}>
                    <line
                      x1={CHART_PADDING.left}
                      y1={y}
                      x2={cardWidth - CHART_PADDING.right}
                      y2={y}
                      stroke="var(--color-border)"
                      strokeDasharray="3 3"
                      strokeOpacity="0.6"
                    />
                    <text
                      x={CHART_PADDING.left - 6}
                      y={y + 3}
                      textAnchor="end"
                      fill="var(--color-muted-foreground)"
                      fontSize="12"
                      fontFamily="var(--font-mono), monospace"
                    >
                      {val}M
                    </text>
                  </g>
                )
              })}

              {rxArea && <path d={rxArea} fill={`url(#node-net-${node.id})`} />}
              {rxLine && (
                <path
                  d={rxLine}
                  fill="none"
                  stroke="var(--color-foreground)"
                  strokeWidth="1.25"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              )}
              {txLine && (
                <path
                  d={txLine}
                  fill="none"
                  stroke="var(--color-muted-foreground)"
                  strokeWidth="1.25"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              )}

              {/* Hover crosshair */}
              {hoverIndex !== null && rxCoords[activeIndex] && (
                <g>
                  <line
                    x1={rxCoords[activeIndex].x}
                    y1={CHART_PADDING.top}
                    x2={rxCoords[activeIndex].x}
                    y2={CHART_PADDING.top + CHART_INNER_HEIGHT}
                    stroke="var(--color-foreground)"
                    strokeWidth="1"
                    strokeDasharray="2 2"
                    opacity="0.75"
                  />
                  <circle
                    cx={rxCoords[activeIndex].x}
                    cy={rxCoords[activeIndex].y}
                    r="3.5"
                    fill="var(--color-background)"
                    stroke="var(--color-foreground)"
                    strokeWidth="1.5"
                  />
                  {txCoords[activeIndex] && (
                    <circle
                      cx={txCoords[activeIndex].x}
                      cy={txCoords[activeIndex].y}
                      r="3.5"
                      fill="var(--color-background)"
                      stroke="var(--color-muted-foreground)"
                      strokeWidth="1.5"
                    />
                  )}
                </g>
              )}

              {/* Hover columns */}
              {rxCoords.map((c, idx) => {
                const colW = innerCardWidth / Math.max(1, rxCoords.length)
                return (
                  <rect
                    key={idx}
                    x={Math.max(CHART_PADDING.left, c.x - colW / 2)}
                    y={CHART_PADDING.top}
                    width={colW}
                    height={CHART_INNER_HEIGHT}
                    fill="transparent"
                    className="cursor-crosshair"
                    onMouseEnter={() => setHoverIndex(idx)}
                  />
                )
              })}
            </svg>
          </div>
        </div>
      </div>
    </div>
  )
}

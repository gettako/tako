"use client"

import * as React from "react"

import { Button } from "@/components/ui/button"
import { LoadError } from "@/components/ui/load-error"
import { useServiceMetrics } from "@/hooks/use-services"

const METRICS_POLL_INTERVAL_MS = 5_000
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

type TimeRange = "15m" | "1h" | "6h" | "24h"
type MetricMode = "cpu" | "memory" | "network"

interface ServiceMetricsChartProps {
  serviceId: string
  serviceSlug: string
  cpuLimit?: number
  memoryLimitMb?: number
}

interface ServicePoint {
  time: string
  cpu: number
  memoryMb: number
  memoryPercent: number
  networkRx: number
  networkTx: number
}

export function ServiceMetricsChart({
  serviceId,
  serviceSlug,
  cpuLimit = 1.0,
  memoryLimitMb = 1024,
}: ServiceMetricsChartProps) {
  const [range, setRange] = React.useState<TimeRange>("1h")
  const [mode, setMode] = React.useState<MetricMode>("cpu")
  const [points, setPoints] = React.useState<ServicePoint[]>([])
  const [hoverIndex, setHoverIndex] = React.useState<number | null>(null)

  const containerRef = React.useRef<HTMLDivElement>(null)
  const [containerWidth, setContainerWidth] =
    React.useState<number>(CHART_WIDTH)

  React.useEffect(() => {
    if (!containerRef.current) return
    const updateSize = () => {
      if (containerRef.current) {
        const clientWidth = containerRef.current.clientWidth
        if (clientWidth > 0) {
          setContainerWidth(clientWidth)
        }
      }
    }
    updateSize()
    const ro = new ResizeObserver(updateSize)
    ro.observe(containerRef.current)
    return () => ro.disconnect()
  }, [])

  const chartWidth = Math.max(containerWidth, 320)
  const innerChartWidth = Math.max(
    1,
    chartWidth - CHART_PADDING.left - CHART_PADDING.right
  )

  const metricsQuery = useServiceMetrics(serviceId, range, true)
  const { data: rawMetrics, isLoading } = metricsQuery
  const isUnreadable = metricsQuery.isError && !rawMetrics

  React.useEffect(() => {
    if (Array.isArray(rawMetrics) && rawMetrics.length > 0) {
      const mapped: ServicePoint[] = rawMetrics.map((p) => {
        const d = new Date(p.timestamp)
        const timeStr = !isNaN(d.getTime())
          ? d.toTimeString().slice(0, 5)
          : p.timestamp
        return {
          time: timeStr,
          cpu: Math.max(0, Math.round(p.cpu * 100) / 100),
          memoryMb: Math.max(0, p.memory),
          memoryPercent:
            p.memoryPercent ??
            Math.min(
              100,
              Math.round((p.memory / (memoryLimitMb || 1024)) * 100)
            ),
          networkRx: Math.max(0, Math.round(p.networkRx * 10) / 10),
          networkTx: Math.max(0, Math.round(p.networkTx * 10) / 10),
        }
      })
      setPoints(mapped)
    }
  }, [rawMetrics, memoryLimitMb])

  // Extract values based on active mode
  const values = React.useMemo(() => {
    if (points.length === 0) {
      return Array.from({ length: 120 }, () => 0)
    }
    switch (mode) {
      case "cpu":
        return points.map((p) => p.cpu)
      case "memory":
        return points.map((p) => p.memoryMb)
      case "network":
        return points.map((p) => p.networkRx + p.networkTx)
    }
  }, [points, mode])

  const { minVal, maxVal, currentVal, peakVal, avgVal, unit } =
    React.useMemo(() => {
      if (values.length === 0) {
        return {
          minVal: 0,
          maxVal: 100,
          currentVal: 0,
          peakVal: 0,
          avgVal: 0,
          unit: "%",
        }
      }

      let u = "%"
      let minBound = 0
      let maxBound = 100

      if (mode === "cpu") {
        u = "%"
        const maxData = Math.max(...values, 1)
        maxBound = Math.max(20, Math.ceil(maxData * 1.2))
      } else if (mode === "memory") {
        u = "MB"
        maxBound = Math.max(memoryLimitMb, Math.max(...values, 128))
      } else {
        u = "KB/s"
        const maxData = Math.max(...values, 10)
        maxBound = Math.ceil(maxData * 1.25)
      }

      const cur = values[values.length - 1] ?? 0
      const peak = Math.max(...values, 0)
      const sum = values.reduce((acc, v) => acc + v, 0)
      const avg = Number((sum / values.length).toFixed(1))

      return {
        minVal: minBound,
        maxVal: maxBound,
        currentVal: cur,
        peakVal: peak,
        avgVal: avg,
        unit: u,
      }
    }, [values, mode, memoryLimitMb])

  const coords = React.useMemo(() => {
    return getChartCoordinates(values, minVal, maxVal, chartWidth)
  }, [values, minVal, maxVal, chartWidth])

  const linePath = React.useMemo(
    () => buildSmoothChartLine(coords, chartWidth),
    [coords, chartWidth]
  )
  const areaPath = React.useMemo(
    () => buildSmoothChartArea(coords, chartWidth),
    [coords, chartWidth]
  )

  const activePoint =
    hoverIndex !== null && hoverIndex < points.length
      ? points[hoverIndex]
      : null

  const activeCoord =
    hoverIndex !== null && hoverIndex < coords.length
      ? coords[hoverIndex]
      : null

  return (
    <div className="tk-enter border border-border bg-card">
      {/* Header and Controls */}
      <div className="flex flex-col gap-3 border-b border-border px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex items-center gap-2">
          <h2 className="text-sm font-semibold text-foreground">
            Resource Utilization Trend
          </h2>
          <span className="font-mono text-xs text-muted-foreground">
            {serviceSlug}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {/* Mode Switcher */}
          <div className="flex items-center gap-0.5 text-xs">
            <button
              type="button"
              onClick={() => setMode("cpu")}
              className={cn(
                "flex items-center gap-1 px-2.5 py-1 font-mono transition-colors",
                mode === "cpu"
                  ? "bg-muted font-medium text-foreground"
                  : "text-muted-foreground hover:text-foreground"
              )}
            >
              CPU
            </button>
            <button
              type="button"
              onClick={() => setMode("memory")}
              className={cn(
                "flex items-center gap-1 px-2.5 py-1 font-mono transition-colors",
                mode === "memory"
                  ? "bg-muted font-medium text-foreground"
                  : "text-muted-foreground hover:text-foreground"
              )}
            >
              Memory
            </button>
            <button
              type="button"
              onClick={() => setMode("network")}
              className={cn(
                "flex items-center gap-1 px-2.5 py-1 font-mono transition-colors",
                mode === "network"
                  ? "bg-muted font-medium text-foreground"
                  : "text-muted-foreground hover:text-foreground"
              )}
            >
              Network
            </button>
          </div>

          {/* Time Range Selector */}
          <div className="flex items-center gap-0.5 text-xs">
            {(["15m", "1h", "6h", "24h"] as TimeRange[]).map((r) => (
              <Button
                key={r}
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => {
                  setRange(r)
                }}
                className={cn(
                  "h-6 px-2 font-mono text-xs transition-colors",
                  range === r
                    ? "bg-muted font-semibold text-foreground"
                    : "text-muted-foreground hover:text-foreground"
                )}
              >
                {r}
              </Button>
            ))}
          </div>
        </div>
      </div>

      {!isUnreadable && (
        <div className="grid grid-cols-2 gap-y-px border-b border-border font-mono text-xs sm:grid-cols-4 sm:divide-x sm:divide-border">
          <div className="px-4 py-3">
            <span className="text-xs text-muted-foreground">Current</span>
            <div className="mt-0.5 font-semibold text-foreground">
              {currentVal} {unit}
            </div>
          </div>
          <div className="px-4 py-3">
            <span className="text-xs text-muted-foreground">Peak</span>
            <div className="mt-0.5 font-semibold text-foreground">
              {peakVal} {unit}
            </div>
          </div>
          <div className="px-4 py-3">
            <span className="text-xs text-muted-foreground">Average</span>
            <div className="mt-0.5 font-semibold text-foreground">
              {avgVal} {unit}
            </div>
          </div>
          {mode !== "network" &&
            (mode === "cpu" ? cpuLimit : memoryLimitMb) > 0 && (
              <div className="px-4 py-3">
                <span className="text-xs text-muted-foreground">
                  Allocation limit
                </span>
                <div className="mt-0.5 font-semibold text-muted-foreground">
                  {mode === "cpu" ? `${cpuLimit} vCPU` : `${memoryLimitMb} MB`}
                </div>
              </div>
            )}
        </div>
      )}

      {/* SVG Interactive Chart */}
      <div ref={containerRef} className="relative w-full px-4 py-4">
        {isUnreadable ? (
          <LoadError what="metrics" query={metricsQuery} />
        ) : isLoading && points.length === 0 ? (
          <div className="flex h-44 w-full items-center justify-center font-mono text-xs text-muted-foreground">
            Loading metrics...
          </div>
        ) : points.length === 0 ? (
          <div className="flex h-44 w-full items-center justify-center font-mono text-xs text-muted-foreground">
            No metrics recorded yet for this service.
          </div>
        ) : (
          <svg
            viewBox={`0 0 ${chartWidth} ${CHART_HEIGHT}`}
            className="h-auto w-full overflow-hidden select-none"
            onMouseLeave={() => setHoverIndex(null)}
          >
            <defs>
              <linearGradient
                id={`gradient-${mode}-${serviceId}`}
                x1="0"
                y1="0"
                x2="0"
                y2="1"
              >
                <stop
                  offset="0%"
                  stopColor={
                    mode === "cpu"
                      ? "var(--color-foreground)"
                      : mode === "memory"
                        ? "var(--color-muted-foreground)"
                        : "var(--color-muted-foreground)"
                  }
                  stopOpacity="0.32"
                />
                <stop
                  offset="100%"
                  stopColor={
                    mode === "cpu"
                      ? "var(--color-foreground)"
                      : mode === "memory"
                        ? "var(--color-muted-foreground)"
                        : "var(--color-muted-foreground)"
                  }
                  stopOpacity="0.0"
                />
              </linearGradient>
            </defs>

            {/* Horizontal Grid lines */}
            {[0, 0.25, 0.5, 0.75, 1].map((pct) => {
              const y = CHART_PADDING.top + CHART_INNER_HEIGHT * (1 - pct)
              const val = Math.round(minVal + (maxVal - minVal) * pct)
              return (
                <g key={pct}>
                  <line
                    x1={CHART_PADDING.left}
                    y1={y}
                    x2={chartWidth - CHART_PADDING.right}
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
                    {val}
                  </text>
                </g>
              )
            })}

            {/* Area fill */}
            {areaPath && (
              <path d={areaPath} fill={`url(#gradient-${mode}-${serviceId})`} />
            )}

            {/* Primary stroke line */}
            {linePath && (
              <path
                d={linePath}
                fill="none"
                stroke={
                  mode === "cpu"
                    ? "var(--color-foreground)"
                    : mode === "memory"
                      ? "var(--color-muted-foreground)"
                      : "var(--color-muted-foreground)"
                }
                strokeWidth="1.25"
                strokeLinecap="round"
                strokeLinejoin="round"
              />
            )}

            {/* Crosshair hover state */}
            {activeCoord && activePoint && (
              <g>
                <line
                  x1={activeCoord.x}
                  y1={CHART_PADDING.top}
                  x2={activeCoord.x}
                  y2={CHART_PADDING.top + CHART_INNER_HEIGHT}
                  stroke="var(--color-foreground)"
                  strokeWidth="1"
                  strokeDasharray="2 2"
                  opacity="0.75"
                />
                <circle
                  cx={activeCoord.x}
                  cy={activeCoord.y}
                  r="3.5"
                  fill="var(--color-background)"
                  stroke={
                    mode === "cpu"
                      ? "var(--color-foreground)"
                      : mode === "memory"
                        ? "var(--color-muted-foreground)"
                        : "var(--color-muted-foreground)"
                  }
                  strokeWidth="1.5"
                />
              </g>
            )}

            {/* Hover detection transparent columns */}
            {coords.map((c, idx) => {
              const colWidth = innerChartWidth / Math.max(1, coords.length)
              const colX = Math.max(CHART_PADDING.left, c.x - colWidth / 2)
              return (
                <rect
                  key={idx}
                  x={colX}
                  y={CHART_PADDING.top}
                  width={colWidth}
                  height={CHART_INNER_HEIGHT}
                  fill="transparent"
                  className="cursor-crosshair"
                  onMouseEnter={() => setHoverIndex(idx)}
                />
              )
            })}
          </svg>
        )}

        {/* Hover Tooltip floating badge */}
        {activePoint && activeCoord && (
          <div
            className="pointer-events-none absolute top-1 border border-border/80 bg-popover/95 px-2.5 py-1.5 font-mono text-xs text-popover-foreground"
            style={{
              left: `${Math.max(
                48,
                Math.min(chartWidth - 48, activeCoord.x)
              )}px`,
              transform: "translateX(-50%)",
            }}
          >
            <div className="text-xs text-muted-foreground">
              {activePoint.time}
            </div>
            <div className="font-bold text-foreground">
              {mode === "cpu" && `CPU: ${activePoint.cpu}%`}
              {mode === "memory" &&
                `Memory: ${activePoint.memoryMb} MB (${activePoint.memoryPercent}%)`}
              {mode === "network" &&
                `RX: ${activePoint.networkRx} KB/s • TX: ${activePoint.networkTx} KB/s`}
            </div>
          </div>
        )}
      </div>
    </div>
  )
}

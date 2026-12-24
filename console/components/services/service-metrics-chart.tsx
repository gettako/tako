"use client"

import * as React from "react"

import {
  TimeRangePicker,
  type TimeRange,
} from "@/components/nodes/node-metrics-charts"
import { LoadError } from "@/components/ui/load-error"
import { useServiceMetrics } from "@/hooks/use-services"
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

// Two decimals: an idle container uses less than 0.1% CPU.
const round = (value: number) => Math.round(value * 100) / 100

function average(values: number[]): number {
  return round(values.reduce((sum, v) => sum + v, 0) / values.length)
}

/** One metric over time. The second line, if any, is dashed. */
function MetricChart({
  title,
  value,
  note,
  lines,
  max,
  width,
  hoverIndex,
  onHover,
}: {
  title: string
  value: React.ReactNode
  note: string
  lines: number[][]
  max: number
  width: number
  hoverIndex: number | null
  onHover: (index: number | null) => void
}) {
  const gradientId = React.useId()
  const coords = lines.map((values) =>
    getChartCoordinates(values, 0, max, width)
  )
  const area = buildSmoothChartArea(coords[0], width)
  const innerWidth = width - CHART_PADDING.left - CHART_PADDING.right
  const last = lines[0].length - 1

  const handleMove = (event: React.PointerEvent<SVGSVGElement>) => {
    const box = event.currentTarget.getBoundingClientRect()
    const x = ((event.clientX - box.left) / box.width) * width
    const index = Math.round(((x - CHART_PADDING.left) / innerWidth) * last)
    onHover(Math.min(last, Math.max(0, index)))
  }

  return (
    <div className="min-w-0 p-4">
      <div className="flex flex-wrap items-baseline justify-between gap-x-3">
        <h3 className="text-sm font-medium text-foreground">{title}</h3>
        <span className="text-sm text-foreground tabular-nums">{value}</span>
      </div>
      <p className="text-right text-xs text-muted-foreground tabular-nums">
        {note}
      </p>
      <svg
        viewBox={`0 0 ${width} ${CHART_HEIGHT}`}
        className="mt-2 h-auto w-full cursor-crosshair touch-pan-y select-none"
        aria-hidden="true"
        onPointerMove={handleMove}
        onPointerLeave={() => onHover(null)}
      >
        <defs>
          <linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
            <stop
              offset="0%"
              stopColor="var(--color-foreground)"
              stopOpacity="0.28"
            />
            <stop
              offset="100%"
              stopColor="var(--color-foreground)"
              stopOpacity="0"
            />
          </linearGradient>
        </defs>
        {[0, 0.5, 1].map((part) => {
          const y = CHART_PADDING.top + CHART_INNER_HEIGHT * (1 - part)
          return (
            <g key={part}>
              <line
                x1={CHART_PADDING.left}
                y1={y}
                x2={width - CHART_PADDING.right}
                y2={y}
                stroke="var(--color-border)"
                strokeDasharray="3 3"
              />
              <text
                x={CHART_PADDING.left - 6}
                y={y + 4}
                textAnchor="end"
                fill="var(--color-muted-foreground)"
                fontSize="12"
              >
                {Math.round(max * part)}
              </text>
            </g>
          )
        })}
        {area && <path d={area} fill={`url(#${gradientId})`} />}
        {coords.map((points, line) => (
          <path
            key={line}
            d={buildSmoothChartLine(points, width)}
            fill="none"
            stroke="var(--color-foreground)"
            strokeWidth="1.25"
            strokeLinejoin="round"
            strokeDasharray={line === 0 ? undefined : "4 3"}
          />
        ))}
        {hoverIndex !== null && coords[0][hoverIndex] && (
          <g stroke="var(--color-foreground)">
            <line
              x1={coords[0][hoverIndex].x}
              y1={CHART_PADDING.top}
              x2={coords[0][hoverIndex].x}
              y2={CHART_PADDING.top + CHART_INNER_HEIGHT}
              strokeDasharray="2 2"
            />
            {coords.map((points, line) => (
              <circle
                key={line}
                cx={points[hoverIndex].x}
                cy={points[hoverIndex].y}
                r="3.5"
                fill="var(--color-card)"
                strokeWidth="1.5"
              />
            ))}
          </g>
        )}
      </svg>
    </div>
  )
}

function LineKey({ dashed }: { dashed?: boolean }) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        "mr-1 inline-block w-3 border-t border-foreground align-middle",
        dashed && "border-dashed"
      )}
    />
  )
}

/** CPU, memory and network side by side, so that a rise in one can be compared with the others. */
export function ServiceMetricsChart({
  serviceId,
  memoryLimitMb = 0,
}: {
  serviceId: string
  memoryLimitMb?: number
}) {
  const [range, setRange] = React.useState<TimeRange>("1h")
  const [hoverIndex, setHoverIndex] = React.useState<number | null>(null)
  const [width, setWidth] = React.useState<number>(CHART_WIDTH)

  // Drawn at its real width, so that the labels keep their size.
  const measure = React.useCallback((grid: HTMLDivElement | null) => {
    if (!grid) return
    const observer = new ResizeObserver(() => {
      const chart = grid.querySelector("svg")
      if (chart) setWidth(Math.max(200, chart.getBoundingClientRect().width))
    })
    observer.observe(grid)
    return () => observer.disconnect()
  }, [])

  const metricsQuery = useServiceMetrics(serviceId, range, true)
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
        <TimeRangePicker
          value={range}
          onChange={(next) => {
            setHoverIndex(null)
            setRange(next)
          }}
        />
      </div>

      {metricsQuery.isError && !metricsQuery.data ? (
        <div className="p-4">
          <LoadError what="metrics" query={metricsQuery} />
        </div>
      ) : !shown ? (
        <p className="px-4 py-12 text-center text-xs text-muted-foreground">
          {metricsQuery.isLoading
            ? "Loading metrics..."
            : "No metrics in this range."}
        </p>
      ) : (
        <div ref={measure} className="tk-metrics grid lg:grid-cols-3">
          <MetricChart
            {...chart}
            title="CPU"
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
            value={
              <>
                <LineKey />
                in {shown.rx}
                <span className="ml-3">
                  <LineKey dashed />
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

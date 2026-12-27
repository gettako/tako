"use client"

import * as React from "react"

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

/** Charts are drawn at their real width, so that the labels keep their size. The ref goes on what is around them. */
export function useChartWidth() {
  const [width, setWidth] = React.useState<number>(CHART_WIDTH)
  const measure = React.useCallback((grid: HTMLElement | null) => {
    if (!grid) return
    const observer = new ResizeObserver(() => {
      const chart = grid.querySelector("svg")
      if (chart) setWidth(Math.max(200, chart.getBoundingClientRect().width))
    })
    observer.observe(grid)
    return () => observer.disconnect()
  }, [])
  return [measure, width] as const
}

/** One metric over time. The second line, if any, is dashed. */
export function MetricChart({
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
      {last >= 0 && (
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
      )}
    </div>
  )
}

export function LineKey({ dashed }: { dashed?: boolean }) {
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

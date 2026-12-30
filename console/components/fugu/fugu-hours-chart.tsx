"use client"

import * as React from "react"

import { Segmented } from "@/components/ui/segmented"
import { formatDateTime } from "@/lib/adapters"
import { axisTop, fillHours, VERDICT_FILL } from "@/lib/fugu"
import { cn } from "@/lib/utils"
import type { FuguHour } from "@/services/fugu.service"

export type FuguPeriod = "1" | "7"

const SERIES = [
  { key: "passed", label: "Passed", fill: VERDICT_FILL.allowed },
  { key: "blocked", label: "Blocked", fill: VERDICT_FILL.blocked },
  { key: "banned", label: "Banned", fill: VERDICT_FILL.banned },
] as const

const PERIODS: { id: FuguPeriod; label: string }[] = [
  { id: "1", label: "24 hours" },
  { id: "7", label: "7 days" },
]

/** Caught requests in each hour, split by what happened to them. */
export function FuguHoursChart({
  hours,
  until,
  period,
  onPeriod,
}: {
  hours: FuguHour[]
  /** When the hours were counted. */
  until: number
  period: FuguPeriod
  onPeriod: (period: FuguPeriod) => void
}) {
  const [hovered, setHovered] = React.useState<number | null>(null)
  const bars = fillHours(hours, Number(period), new Date(until))
  const top = axisTop(
    Math.max(...bars.map((h) => h.blocked + h.banned + h.passed))
  )
  const shown = hovered === null ? undefined : bars[hovered]
  const total = (key: (typeof SERIES)[number]["key"]) =>
    shown ? shown[key] : bars.reduce((sum, hour) => sum + hour[key], 0)
  const labels = period === "1" ? 4 : 7

  return (
    <section
      aria-labelledby="fugu-hours"
      className="tk-enter relative flex flex-col border border-border bg-card p-5 sm:px-6"
    >
      <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
        <div className="space-y-1">
          <h2 id="fugu-hours" className="text-sm font-medium text-foreground">
            {shown
              ? formatDateTime(shown.at.toISOString())
              : "Caught requests per hour"}
          </h2>
          <p className="flex gap-4 text-xs text-muted-foreground tabular-nums">
            {SERIES.toReversed().map(({ key, label, fill }) => (
              <Key key={key} className={fill} label={label}>
                {total(key)}
              </Key>
            ))}
          </p>
        </div>
        <Segmented
          label="Period"
          size="sm"
          options={PERIODS}
          value={period}
          onChange={(next) => {
            setHovered(null)
            onPeriod(next)
          }}
        />
      </div>

      <div aria-hidden="true" className="mt-4 flex flex-1 gap-2">
        <div className="flex flex-col justify-between pb-6 text-right text-xs leading-none text-muted-foreground tabular-nums">
          <span>{top.toLocaleString()}</span>
          <span>0</span>
        </div>
        <div className="flex min-w-0 flex-1 flex-col">
          <div className="relative min-h-28 flex-1 border-y border-border">
            <div
              className="absolute inset-0 flex"
              onPointerLeave={() => setHovered(null)}
            >
              {bars.map((hour, i) => (
                <div
                  key={hour.at.getTime()}
                  onPointerEnter={() => setHovered(i)}
                  className={cn(
                    "flex min-w-0 flex-1 flex-col items-center justify-end gap-0.5 px-px",
                    hovered === i && "bg-muted"
                  )}
                >
                  {SERIES.map(({ key, fill }) => (
                    <Bar
                      key={key}
                      value={hour[key]}
                      top={top}
                      className={fill}
                    />
                  ))}
                </div>
              ))}
            </div>
          </div>
          <div className="mt-2 flex h-4 text-xs text-muted-foreground">
            {Array.from({ length: labels }, (_, i) => {
              const at = bars[(i * bars.length) / labels].at
              return (
                <span key={i} className="min-w-0 flex-1 truncate">
                  {period === "1"
                    ? at.toLocaleTimeString(undefined, {
                        hour: "2-digit",
                        minute: "2-digit",
                      })
                    : at.toLocaleDateString(undefined, { weekday: "short" })}
                </span>
              )
            })}
          </div>
        </div>
      </div>

      {/* A table does not shrink by itself, so what hides it is around it. */}
      <div className="sr-only">
        <table>
          <thead>
            <tr>
              <th>Hour</th>
              <th>Banned</th>
              <th>Blocked</th>
              <th>Passed</th>
            </tr>
          </thead>
          <tbody>
            {hours.map((hour) => (
              <tr key={hour.at}>
                <td>{formatDateTime(hour.at)}</td>
                <td>{hour.banned}</td>
                <td>{hour.stopped - hour.banned}</td>
                <td>{hour.passed}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  )
}

function Key({
  label,
  className,
  children,
}: {
  label: string
  className: string
  children: number
}) {
  return (
    <span className="flex items-center gap-1.5">
      <span className={cn("size-2 shrink-0", className)} />
      {label}
      <span className="font-medium text-foreground">
        {children.toLocaleString()}
      </span>
    </span>
  )
}

/** One request among thousands still shows. */
function Bar({
  value,
  top,
  className,
}: {
  value: number
  top: number
  className: string
}) {
  if (value === 0) return null
  return (
    <div
      className={cn("min-h-0.5 w-full max-w-6", className)}
      style={{ height: `${(value / top) * 100}%` }}
    />
  )
}

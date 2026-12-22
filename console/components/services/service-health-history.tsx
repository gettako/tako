"use client"

import * as React from "react"
import { useQuery } from "@tanstack/react-query"

import { Button } from "@/components/ui/button"
import { serviceKeys } from "@/hooks/use-services"
import { formatDateTime } from "@/lib/adapters"
import {
  formatSpan,
  HEALTH_META,
  healthSegments,
  isTrouble,
} from "@/lib/health-history"
import { cn } from "@/lib/utils"
import { getHealthHistory } from "@/services/services.service"
import type { HealthChange } from "@/types/platform"

const HOUR_MS = 60 * 60 * 1000
const SHOWN = 5

function Period({
  label,
  hours,
  changes,
  now,
  uptime,
}: {
  label: string
  hours: number
  changes: HealthChange[]
  now: number
  uptime?: number
}) {
  const segments = healthSegments(changes, now - hours * HOUR_MS, now)
  return (
    <div className="flex items-center gap-3 text-xs">
      <span className="w-14 shrink-0 text-muted-foreground">{label}</span>
      <div aria-hidden="true" className="relative h-5 min-w-0 flex-1 bg-muted">
        {segments.map((s) => (
          <span
            key={s.left}
            className={cn(
              "absolute inset-y-0",
              HEALTH_META[s.state].dotClass,
              // A short outage must stay visible on a bar of seven days.
              isTrouble(s.state) && "z-10 min-w-0.5"
            )}
            style={{ left: `${s.left}%`, width: `${s.width}%` }}
          />
        ))}
      </div>
      <span className="w-20 shrink-0 text-right font-medium text-foreground tabular-nums">
        {uptime === undefined ? "No data" : `${uptime}% up`}
      </span>
    </div>
  )
}

export function ServiceHealthHistory({ serviceId }: { serviceId: string }) {
  const [all, setAll] = React.useState(false)
  const { data, error, dataUpdatedAt } = useQuery({
    queryKey: serviceKeys.health(serviceId),
    queryFn: () => getHealthHistory(serviceId),
    refetchInterval: 30_000,
  })

  const changes = data?.changes ?? []
  const newest = changes
    .map((change, i) => ({
      ...change,
      until: changes[i + 1] ? Date.parse(changes[i + 1].at) : dataUpdatedAt,
    }))
    .reverse()

  return (
    <section
      aria-labelledby="health-heading"
      className="tk-enter border border-border bg-card"
    >
      <h2
        id="health-heading"
        className="border-b border-border px-4 py-3 text-sm font-medium text-foreground"
      >
        Health
      </h2>
      {error ? (
        <p role="alert" className="px-4 py-3 text-xs text-destructive">
          {error.message}
        </p>
      ) : !data ? (
        <p className="px-4 py-3 text-xs text-muted-foreground">Loading...</p>
      ) : changes.length === 0 ? (
        <p className="px-4 py-3 text-xs text-muted-foreground">
          Nothing recorded yet. The history starts once the service runs.
        </p>
      ) : (
        <>
          <div className="space-y-2 px-4 py-4">
            <Period
              label="24 hours"
              hours={24}
              changes={changes}
              now={dataUpdatedAt}
              uptime={data.uptime24h}
            />
            <Period
              label="7 days"
              hours={7 * 24}
              changes={changes}
              now={dataUpdatedAt}
              uptime={data.uptime7d}
            />
          </div>
          <ul className="divide-y divide-border border-t border-border px-4 text-xs">
            {newest.slice(0, all ? undefined : SHOWN).map((change) => (
              <li
                key={`${change.at} ${change.state}`}
                className="flex flex-wrap items-center gap-x-3 gap-y-0.5 py-2"
              >
                <span
                  className={cn(
                    "size-2 shrink-0",
                    HEALTH_META[change.state].dotClass
                  )}
                />
                <span className="font-medium text-foreground">
                  {HEALTH_META[change.state].label}
                </span>
                <span className="min-w-0 break-words text-muted-foreground">
                  {change.detail}
                </span>
                <span className="ml-auto text-muted-foreground tabular-nums">
                  {formatDateTime(change.at)}, for{" "}
                  {formatSpan(change.until - Date.parse(change.at))}
                </span>
              </li>
            ))}
          </ul>
          {changes.length > SHOWN && (
            <div className="border-t border-border p-1.5">
              <Button
                variant="ghost"
                size="sm"
                className="text-xs"
                onClick={() => setAll((v) => !v)}
              >
                {all ? "Show fewer" : `Show all ${changes.length} changes`}
              </Button>
            </div>
          )}
        </>
      )}
    </section>
  )
}

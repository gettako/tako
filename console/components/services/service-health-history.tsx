"use client"

import * as React from "react"
import { useQuery } from "@tanstack/react-query"

import { Button } from "@/components/ui/button"
import { Timeline, TimelineItem } from "@/components/ui/timeline"
import { serviceKeys } from "@/hooks/use-services"
import { formatDateTime } from "@/lib/adapters"
import {
  describeSlot,
  formatSpan,
  HEALTH_META,
  healthSlots,
} from "@/lib/health-history"
import { cn } from "@/lib/utils"
import { getHealthHistory } from "@/services/services.service"
import type { HealthChange } from "@/types/platform"

const HOUR_MS = 60 * 60 * 1000
const SHOWN = 5

function Period({
  label,
  hours,
  slots,
  changes,
  now,
  uptime,
}: {
  label: string
  hours: number
  slots: number
  changes: HealthChange[]
  now: number
  uptime?: number
}) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 text-xs">
      <span className="w-14 shrink-0 text-muted-foreground">{label}</span>
      {/* The list below says the same in text. */}
      <div
        aria-hidden="true"
        className="order-last flex h-6 basis-full gap-[3px] sm:order-none sm:flex-1 sm:basis-0"
      >
        {healthSlots(changes, now - hours * HOUR_MS, now, slots).map(
          (slot, i) => (
            <span
              // The times move with each refresh; the box under the pointer has to stay.
              key={i}
              title={`${formatSlotTime(slot.from)} to ${formatSlotTime(slot.until)}: ${describeSlot(slot)}`}
              className={cn(
                "flex-1 rounded-[3px] hover:opacity-70",
                slot.spans[0]
                  ? HEALTH_META[slot.spans[0].state].dotClass
                  : "bg-muted"
              )}
            />
          )
        )}
      </div>
      <span className="w-20 shrink-0 text-right font-medium text-foreground tabular-nums">
        {uptime === undefined ? "No data" : `${uptime}% up`}
      </span>
    </div>
  )
}

function formatSlotTime(ms: number): string {
  return new Date(ms).toLocaleString(undefined, {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  })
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
              slots={24}
              changes={changes}
              now={dataUpdatedAt}
              uptime={data.uptime24h}
            />
            <Period
              label="7 days"
              hours={7 * 24}
              slots={7}
              changes={changes}
              now={dataUpdatedAt}
              uptime={data.uptime7d}
            />
          </div>
          <Timeline className="border-t border-border px-4 pt-4">
            {newest.slice(0, all ? undefined : SHOWN).map((change) => (
              <TimelineItem
                key={`${change.at} ${change.state}`}
                dotClass={HEALTH_META[change.state].dotClass}
                title={HEALTH_META[change.state].label}
                time={`${formatDateTime(change.at)}, for ${formatSpan(change.until - Date.parse(change.at))}`}
              >
                {change.detail}
              </TimelineItem>
            ))}
          </Timeline>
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

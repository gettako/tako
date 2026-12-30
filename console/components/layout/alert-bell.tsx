"use client"

import Link from "next/link"
import { BellIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { useAlerts } from "@/hooks/use-settings"
import { formatRelativeTime } from "@/lib/adapters"
import { ALERT_NAMES, alertHref } from "@/lib/alerts"

/** What is wrong right now. It empties by itself, so nothing is marked as read. */
export function AlertBell() {
  const { data, isError } = useAlerts()
  const firing = data?.firing ?? []
  const label = firing.length > 0 ? `Alerts: ${firing.length} firing` : "Alerts"

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            className="relative text-muted-foreground hover:text-foreground"
            aria-label={label}
            title={label}
          >
            <BellIcon className="size-4" />
            {firing.length > 0 && (
              <span className="absolute -top-0.5 -right-0.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-destructive px-1 text-[10px] leading-none font-semibold text-white tabular-nums">
                {firing.length > 99 ? "99+" : firing.length}
              </span>
            )}
          </Button>
        }
      />
      <DropdownMenuContent
        sideOffset={8}
        className="max-h-96 w-80 max-w-[calc(100vw-2rem)] overflow-y-auto"
      >
        {firing.map((alert) => (
          <DropdownMenuItem
            key={`${alert.rule}-${alert.serviceId ?? alert.nodeId ?? ""}-${alert.name}`}
            className="items-baseline justify-between gap-3 py-2"
            render={<Link href={alertHref(alert)} />}
          >
            <span className="min-w-0">
              <span className="block font-medium">
                {ALERT_NAMES[alert.rule]}
              </span>
              <span className="block break-words text-muted-foreground">
                {alert.name}
              </span>
            </span>
            {alert.since && (
              <span className="shrink-0 text-muted-foreground tabular-nums">
                {formatRelativeTime(alert.since)}
              </span>
            )}
          </DropdownMenuItem>
        ))}
        {firing.length === 0 && (
          <p className="px-2.5 py-2 text-xs text-muted-foreground">
            {data
              ? "Nothing is wrong."
              : isError
                ? "The alerts could not be read."
                : "Loading..."}
          </p>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

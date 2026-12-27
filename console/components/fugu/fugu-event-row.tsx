import type * as React from "react"
import Link from "next/link"

import { formatDateTime, formatRelativeTime } from "@/lib/adapters"
import { describeFuguAction } from "@/lib/fugu"
import { cn } from "@/lib/utils"
import type { FuguEvent } from "@/services/fugu.service"

/** A request Fugu caught, in the list of one service or of all. */
export function FuguEventRow({
  event,
  showService = false,
  action,
}: {
  event: FuguEvent
  showService?: boolean
  action?: React.ReactNode
}) {
  const { label, refused } = describeFuguAction(event.action)

  return (
    <li
      className={cn(
        "flex flex-col gap-2 px-5 py-4 text-[13px] leading-5 sm:px-6 md:grid md:gap-4 md:py-3",
        showService
          ? "md:grid-cols-[11rem_minmax(0,1fr)_minmax(0,8rem)_4.5rem]"
          : "md:grid-cols-[11rem_minmax(0,1fr)_4.5rem_6rem]"
      )}
    >
      <p className="flex items-start gap-2 text-foreground">
        <span
          className={cn(
            "mt-1.5 size-2 shrink-0",
            refused ? "bg-destructive" : "bg-amber-500"
          )}
        />
        {label}
      </p>
      <div className="font-mono wrap-anywhere text-muted-foreground">
        <p className="text-foreground">
          {event.method} {event.host}
          {event.path}
          {event.query && `?${event.query}`}
        </p>
        <p>From {event.clientIp}</p>
        {event.rules.map((rule, i) => (
          <p key={i} title={rule.variables.join(", ") || undefined}>
            {rule.name}
          </p>
        ))}
      </div>
      {showService && (
        <Link
          href={`/projects/${event.projectId}/services/${event.serviceId}?tab=fugu`}
          className="wrap-anywhere text-foreground underline underline-offset-4 hover:text-primary max-md:flex max-md:min-h-11 max-md:items-center md:self-start"
        >
          {event.serviceName}
        </Link>
      )}
      <time
        dateTime={event.at}
        title={formatDateTime(event.at)}
        className="text-muted-foreground"
      >
        {formatRelativeTime(event.at)}
      </time>
      {action}
    </li>
  )
}

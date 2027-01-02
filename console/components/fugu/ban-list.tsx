"use client"

import * as React from "react"
import Link from "next/link"

import { Button } from "@/components/ui/button"
import { failureMessage } from "@/lib/failure"
import { formatSpan } from "@/lib/health-history"
import { cn } from "@/lib/utils"
import type { FuguBanSource } from "@/services/fugu.service"

interface Ban {
  id: string
  address: string
  since: string
  until: string
  manual?: boolean
  /** Where a shared ban came from. */
  from?: FuguBanSource[]
}

/** The bans that are not over, also before the server is asked again. */
export function useGoingOn<T extends Ban>(bans: T[]): (T & { left: number })[] {
  const [now, setNow] = React.useState(Date.now)
  React.useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [])
  return bans
    .map((ban) => ({ ...ban, left: Date.parse(ban.until) - now }))
    .filter(({ left }) => left > 0)
}

/** The services whose bans made a shared one. */
export function BanSources({ services }: { services: FuguBanSource[] }) {
  return services.map((service, i) => (
    <React.Fragment key={service.id}>
      {i > 0 && (i === services.length - 1 ? " and " : ", ")}
      <Link
        href={`/projects/${service.projectId}/services/${service.id}?tab=fugu`}
        className="underline underline-offset-4 hover:text-primary"
      >
        {service.name}
      </Link>
    </React.Fragment>
  ))
}

/** Without `lift` nobody can end them here. */
export function BanList({
  bans,
  lift,
}: {
  bans: (Ban & { left: number })[]
  lift?: {
    mutate: (id: string) => void
    isPending: boolean
    error: Error | null
  }
}) {
  return (
    <>
      {lift?.error && (
        <p role="alert" className="px-5 py-3 text-xs text-destructive sm:px-6">
          {failureMessage("lift the ban", lift.error)}
        </p>
      )}
      <ul className="max-h-72 divide-y divide-border overflow-y-auto">
        {bans.map((ban) => (
          <li
            key={ban.address}
            className="flex items-center justify-between gap-x-3 gap-y-1 px-5 py-2.5 text-xs max-sm:flex-wrap sm:px-6"
          >
            <span
              className={cn(
                "min-w-0 flex-1 wrap-anywhere text-muted-foreground",
                ban.from && "max-sm:basis-full"
              )}
            >
              <span className="font-mono text-foreground">{ban.address}</span>
              {ban.manual && " by hand"}
              {ban.from && (
                <>
                  {" shared from "}
                  <BanSources services={ban.from} />
                </>
              )}
            </span>
            <time
              dateTime={ban.until}
              title={`Since ${new Date(ban.since).toLocaleString()}, until ${new Date(ban.until).toLocaleString()}`}
              className="shrink-0 text-muted-foreground tabular-nums"
            >
              {formatSpan(ban.left)} left
            </time>
            {lift && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="max-sm:min-h-11"
                aria-label={`Lift the ban of ${ban.address}${ban.from ? " everywhere" : ""}`}
                disabled={lift.isPending}
                onClick={() => lift.mutate(ban.id)}
              >
                {ban.from ? "Lift Everywhere" : "Lift"}
              </Button>
            )}
          </li>
        ))}
      </ul>
    </>
  )
}

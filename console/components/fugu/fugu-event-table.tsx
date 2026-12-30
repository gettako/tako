"use client"

import * as React from "react"
import Link from "next/link"
import { EyeIcon } from "@phosphor-icons/react"

import { AddressButton } from "@/components/fugu/address-dialog"
import { AttackLabel } from "@/components/fugu/attack-label"
import { GeoCredit } from "@/components/fugu/geo-credit"
import { InspectEventDialog } from "@/components/fugu/inspect-event-dialog"
import { Button } from "@/components/ui/button"
import type { FuguPages } from "@/hooks/use-fugu"
import { formatDateTime, formatRelativeTime } from "@/lib/adapters"
import {
  attackKinds,
  describeFuguAction,
  describeRepeats,
  eventUrl,
  fuguVerdict,
  VERDICT_FILL,
} from "@/lib/fugu"
import { cn } from "@/lib/utils"
import type { FuguEvent, FuguEventFilters } from "@/services/fugu.service"

/** Attacks Fugu caught, one line for all repeats, of one service or of all. Inspect has the rest. */
export function FuguEventTable({
  events,
  filters,
  pages,
  showService = false,
  action,
  onSearch,
}: {
  events: FuguEvent[]
  /** What the events were chosen by. */
  filters: FuguEventFilters
  pages: FuguPages
  showService?: boolean
  action?: (event: FuguEvent) => React.ReactNode
  /** Lists the events that contain a text. */
  onSearch?: (text: string) => void
}) {
  const [inspecting, setInspecting] = React.useState<FuguEvent | null>(null)
  const top = React.useRef<HTMLDivElement>(null)
  const turn = (page?: () => void) => {
    page?.()
    top.current?.scrollIntoView({ block: "start" })
  }

  return (
    <div ref={top} className="@container scroll-mt-4">
      <table className="w-full table-fixed text-left text-[13px]">
        <thead className="border-b border-border tk-label text-muted-foreground @max-2xl:sr-only">
          <tr>
            <th className="w-24 py-2.5 pr-3 pl-6">Time</th>
            <th className="w-32 px-3 py-2.5 @4xl:w-40">Result</th>
            <th className="w-36 px-3 py-2.5 @4xl:w-40 @5xl:w-44">Attack</th>
            <th className="w-18 px-3 py-2.5 @5xl:w-28">Count</th>
            <th className="px-3 py-2.5">Request</th>
            <th className="w-36 px-3 py-2.5 @max-4xl:hidden">IP address</th>
            {showService && (
              <th className="w-36 px-3 py-2.5 @max-4xl:hidden">Service</th>
            )}
            <th className={cn("py-2.5 pr-6 pl-3", action ? "w-44" : "w-18")}>
              <span className="sr-only">Actions</span>
            </th>
          </tr>
        </thead>
        <tbody className="divide-y divide-border">
          {events.map((event) => (
            <EventRow
              key={event.seq}
              event={event}
              showService={showService}
              action={action?.(event)}
              onInspect={() => setInspecting(event)}
            />
          ))}
        </tbody>
      </table>
      {events.length === 0 && (
        <p className="px-6 py-4 text-xs text-muted-foreground">
          No older requests.
        </p>
      )}
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 border-t border-border px-5 py-3 empty:hidden sm:px-6">
        {events.some(({ country, asn }) => country || asn) && <GeoCredit />}
        {(pages.onOlder || pages.onNewer) && (
          <nav
            aria-label="Pages"
            className="ml-auto flex items-center gap-2 text-xs text-muted-foreground tabular-nums"
          >
            <span className="mr-2">Page {pages.page.toLocaleString()}</span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="max-sm:min-h-11"
              disabled={!pages.onNewer || pages.isLoading}
              onClick={() => turn(pages.onNewer)}
            >
              Newer
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="max-sm:min-h-11"
              disabled={!pages.onOlder || pages.isLoading}
              onClick={() => turn(pages.onOlder)}
            >
              Older
            </Button>
          </nav>
        )}
      </div>
      {inspecting && (
        <InspectEventDialog
          event={inspecting}
          filters={filters}
          onSearch={onSearch}
          onClose={() => setInspecting(null)}
        />
      )}
    </div>
  )
}

function EventRow({
  event,
  showService,
  action,
  onInspect,
}: {
  event: FuguEvent
  showService: boolean
  action?: React.ReactNode
  onInspect: () => void
}) {
  const { label } = describeFuguAction(event.action)
  const kinds = attackKinds(event.rules)
  const repeats = describeRepeats(event)
  const path = event.path + (event.query ? `?${event.query}` : "")

  // Without room for columns a row is a block with one line for each cell.
  return (
    <tr className="transition-colors hover:bg-muted/30 @max-2xl:grid @max-2xl:grid-cols-[minmax(0,1fr)_auto] @max-2xl:gap-x-3 @max-2xl:gap-y-1 @max-2xl:px-5 @max-2xl:py-4 @2xl:[&>td]:py-2">
      <td className="whitespace-nowrap text-muted-foreground @max-2xl:order-2 @max-2xl:text-right @2xl:pr-3 @2xl:pl-6">
        <time dateTime={event.at} title={formatDateTime(event.at)}>
          {formatRelativeTime(event.at)}
        </time>
      </td>
      <td
        title={label}
        className="text-foreground @max-2xl:order-1 @2xl:truncate @2xl:px-3"
      >
        <span
          className={cn(
            "mr-2 inline-block size-2",
            VERDICT_FILL[fuguVerdict(event.action)]
          )}
        />
        {label}
      </td>
      <td
        title={kinds.join(", ") || undefined}
        className="text-foreground @max-2xl:order-3 @max-2xl:col-span-2 @max-2xl:empty:hidden @2xl:px-3"
      >
        {kinds.length > 0 && (
          <span className="flex gap-1.5">
            <AttackLabel label={kinds[0]} className="truncate" />
            {kinds.length > 1 && (
              <span className="shrink-0 text-muted-foreground">
                +{kinds.length - 1} more
              </span>
            )}
          </span>
        )}
      </td>
      <td
        title={repeats}
        className="truncate text-foreground tabular-nums @max-2xl:order-6 @max-2xl:text-right @2xl:px-3"
      >
        {repeats.split(" in ")[0]}
        {repeats.includes(" in ") && (
          <span className="text-muted-foreground @2xl:@max-5xl:hidden">
            {" "}
            in {repeats.split(" in ")[1]}
          </span>
        )}
      </td>
      <td
        title={`${event.method} ${eventUrl(event)}`}
        className="truncate font-mono text-foreground @max-2xl:order-4 @max-2xl:col-span-2 @2xl:px-3"
      >
        {event.method} {path}
      </td>
      <td
        title={event.clientIp}
        className="truncate font-mono text-muted-foreground @max-2xl:order-5 @2xl:px-3 @2xl:@max-4xl:hidden"
      >
        <AddressButton
          address={event.clientIp}
          className="max-w-full truncate max-md:min-h-11"
        />
      </td>
      {showService && (
        <td className="@max-2xl:order-7 @max-2xl:self-center @2xl:truncate @2xl:px-3 @2xl:@max-4xl:hidden">
          <Link
            href={`/projects/${event.projectId}/services/${event.serviceId}?tab=fugu`}
            title={event.serviceName}
            className="wrap-anywhere text-foreground underline underline-offset-4 hover:text-primary max-md:min-h-11 @max-2xl:flex @max-2xl:items-center"
          >
            {event.serviceName}
          </Link>
        </td>
      )}
      <td
        className={cn(
          "@max-2xl:order-8 @2xl:pr-6 @2xl:pl-3",
          !showService && "@max-2xl:col-span-2"
        )}
      >
        <div
          className={cn(
            "flex items-center gap-2 @2xl:justify-end",
            showService && "justify-end"
          )}
        >
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            className="text-muted-foreground hover:text-foreground max-md:size-11"
            aria-label="Inspect"
            title="Inspect"
            onClick={onInspect}
          >
            <EyeIcon />
          </Button>
          {action}
        </div>
      </td>
    </tr>
  )
}

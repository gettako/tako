"use client"

import * as React from "react"
import { MagnifyingGlassIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { LoadError } from "@/components/ui/load-error"
import { useFuguRepeats } from "@/hooks/use-fugu"
import { formatDateTime } from "@/lib/adapters"
import { copyToClipboard } from "@/lib/clipboard"
import {
  describeFuguAction,
  describeRule,
  eventUrl,
  fuguReport,
  readableUrl,
} from "@/lib/fugu"
import type { FuguEvent, FuguEventFilters } from "@/services/fugu.service"

/** All that is known about a caught request, and about each of its repeats. */
export function InspectEventDialog({
  event: newest,
  filters,
  onSearch,
  onClose,
}: {
  event: FuguEvent
  /** What the list with this event was chosen by. */
  filters: FuguEventFilters
  /** Lists the events that contain a text. */
  onSearch?: (text: string) => void
  onClose: () => void
}) {
  const [copied, setCopied] = React.useState(false)
  const [index, setIndex] = React.useState(0)
  const count = newest.count ?? 1
  const repeats = useFuguRepeats(
    { ...filters, group: newest.groupId },
    count > 1
  )
  // Those that came after the list was made are left out.
  const events = (repeats.data?.pages.flat() ?? []).filter(
    ({ seq }) => seq <= newest.seq
  )
  const event = events[index] ?? newest
  const showOlder = async () => {
    if (index + 1 >= events.length && repeats.hasNextPage) {
      const { isError } = await repeats.fetchNextPage()
      if (isError) return
    }
    setIndex(index + 1)
  }
  const url = eventUrl(event)
  const readable = readableUrl(url)

  const handleCopy = async () => {
    if (!(await copyToClipboard(fuguReport(event)))) return
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[85svh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <MagnifyingGlassIcon className="size-4 shrink-0" />
            {describeFuguAction(event.action).label}
          </DialogTitle>
          <DialogDescription>
            {event.serviceName}, {formatDateTime(event.at)}
          </DialogDescription>
        </DialogHeader>

        {count > 1 && (
          <div className="flex items-center justify-between gap-3 text-sm">
            <p className="text-muted-foreground tabular-nums">
              {(index + 1).toLocaleString()} of {count.toLocaleString()}
            </p>
            <div className="flex gap-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="max-sm:min-h-11"
                disabled={index === 0}
                onClick={() => setIndex(index - 1)}
              >
                Newer
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="max-sm:min-h-11"
                disabled={
                  index + 1 >= count ||
                  repeats.isFetching ||
                  (index + 1 >= events.length && !repeats.hasNextPage)
                }
                onClick={() => void showOlder()}
              >
                Older
              </Button>
            </div>
          </div>
        )}
        <LoadError what="the repeats" query={repeats} />

        <dl className="space-y-4 text-sm">
          <Item label="Request">
            <Code>
              {event.method} {url}
            </Code>
          </Item>
          {readable !== url && (
            <Item label="Readable">
              <Code>{readable}</Code>
            </Item>
          )}
          {event.rules.length > 0 && (
            <Item label="Matched">
              <ul className="space-y-2">
                {event.rules.map((rule, i) => (
                  <li key={i}>
                    <p className="text-foreground">
                      {describeRule(rule.name) ?? rule.name}
                    </p>
                    <p className="font-mono text-xs wrap-anywhere text-muted-foreground">
                      {[describeRule(rule.name) && rule.name, ...rule.variables]
                        .filter(Boolean)
                        .join(", ")}
                    </p>
                  </li>
                ))}
              </ul>
            </Item>
          )}
          <Item label="IP address">
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
              <span className="font-mono text-[13px] wrap-anywhere select-all">
                {event.clientIp}
              </span>
              {onSearch && (
                <button
                  type="button"
                  className="underline underline-offset-4 hover:text-primary max-md:min-h-11"
                  onClick={() => {
                    onSearch(event.clientIp)
                    onClose()
                  }}
                >
                  Show all from this address
                </button>
              )}
            </div>
          </Item>
          {event.userAgent && (
            <Item label="Browser or tool">
              <span className="font-mono text-[13px] wrap-anywhere">
                {event.userAgent}
              </span>
            </Item>
          )}
          {event.engineMs !== undefined && (
            <Item label="Check took">
              {event.engineMs < 1 ? "< 1 ms" : `${event.engineMs} ms`}
            </Item>
          )}
          <Item label="Code on the block page">
            <span className="font-mono text-[13px] wrap-anywhere select-all">
              {event.id}
            </span>
          </Item>
        </dl>

        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="max-sm:min-h-11"
            onClick={onClose}
          >
            Close
          </Button>
          <Button
            type="button"
            size="sm"
            className="max-sm:min-h-11"
            onClick={() => void handleCopy()}
          >
            {copied ? "Copied" : "Copy report"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function Item({
  label,
  children,
}: {
  label: string
  children: React.ReactNode
}) {
  return (
    <div className="space-y-1">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-foreground">{children}</dd>
    </div>
  )
}

function Code({ children }: { children: React.ReactNode }) {
  return (
    <p className="max-h-48 overflow-y-auto border border-border bg-muted/50 p-3 font-mono text-[13px] wrap-anywhere whitespace-pre-wrap select-text">
      {children}
    </p>
  )
}

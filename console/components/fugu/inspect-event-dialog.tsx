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
import { formatDateTime } from "@/lib/adapters"
import { copyToClipboard } from "@/lib/clipboard"
import {
  describeFuguAction,
  describeRule,
  eventUrl,
  fuguReport,
  readableUrl,
} from "@/lib/fugu"
import type { FuguEvent } from "@/services/fugu.service"

/** All that is known about a caught request. */
export function InspectEventDialog({
  event,
  onSearch,
  onClose,
}: {
  event: FuguEvent
  /** Lists the events that contain a text. */
  onSearch?: (text: string) => void
  onClose: () => void
}) {
  const [copied, setCopied] = React.useState(false)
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

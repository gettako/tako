"use client"

import * as React from "react"
import { MagnifyingGlassIcon } from "@phosphor-icons/react"

import { AttackLabel } from "@/components/fugu/attack-label"
import { BanAddress } from "@/components/fugu/ban-address"
import { GeoCredit } from "@/components/fugu/geo-credit"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Flag } from "@/components/ui/flag"
import { LoadError } from "@/components/ui/load-error"
import { usePlatformData } from "@/context/platform-data-context"
import { useForgetFuguAddress, useFuguRepeats } from "@/hooks/use-fugu"
import { countryFlag, countryName, formatDateTime } from "@/lib/adapters"
import { copyToClipboard } from "@/lib/clipboard"
import { confirmAction } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import {
  describeFuguAction,
  describeRule,
  fuguReport,
  fuguVerdict,
  matchedProfile,
  requestParts,
  type FuguVerdict,
  type RequestPart,
} from "@/lib/fugu"
import { isAdminRole } from "@/lib/roles"
import { cn } from "@/lib/utils"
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
  const { currentUser } = usePlatformData()
  const forget = useForgetFuguAddress()
  const [banning, setBanning] = React.useState(false)
  const handleForget = async () => {
    const address = event.clientIp
    let confirmed = await confirmAction({
      title: `Delete all from ${address}?`,
      description:
        "Deletes the caught requests of this address from all services, and the alerts of CrowdSec about it on the nodes. This cannot be undone. A ban goes on until it ends.",
      label: "Delete",
      destructive: true,
    })
    while (confirmed) {
      let left
      try {
        left = (await forget.mutateAsync(address)).failed
      } catch {
        return // shown in the dialog
      }
      onClose()
      if (left.length === 0) return
      // This dialog is gone with the requests, so the page asks.
      confirmed = await confirmAction({
        title: "CrowdSec still has alerts of this address",
        description: `The caught requests are deleted. The alerts end by themselves within 7 days. Not deleted on ${left.map(({ node, error }) => `${node} (${error})`).join(", ")}.`,
        label: "Try again",
      })
    }
  }
  const parts = requestParts(event)
  const profile = matchedProfile(event.rules)

  const handleCopy = async () => {
    if (!(await copyToClipboard(fuguReport(event)))) return
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[85svh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader className="flex-row items-start justify-between gap-4 pr-8 text-left">
          <div className="min-w-0 space-y-2">
            <DialogTitle className="flex items-center gap-2 font-mono text-lg leading-tight sm:text-xl">
              <MagnifyingGlassIcon className="size-4 shrink-0" />
              <span className="wrap-anywhere select-all">{event.clientIp}</span>
            </DialogTitle>
            <SourcePlace event={event} />
            <DialogDescription>
              {event.serviceName}, {formatDateTime(event.at)}
            </DialogDescription>
          </div>
          <VerdictStamp verdict={fuguVerdict(event.action)} />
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

        <Section title="Request">
          <Item label="Method">
            <Code>{event.method}</Code>
          </Item>
          <Item label="Host">
            <Code>{event.host}</Code>
          </Item>
          <Item label="Path">
            <Code>
              <Matched part={parts.path} />
            </Code>
          </Item>
          {parts.query.length > 0 && (
            <Item label="Query">
              <ul className="max-h-48 space-y-1 overflow-y-auto">
                {parts.query.map((part, i) => (
                  <li key={i}>
                    <Code>
                      <span className="text-muted-foreground">
                        {part.name}={" "}
                      </span>
                      <Matched part={part} />
                    </Code>
                  </li>
                ))}
              </ul>
            </Item>
          )}
          {parts.userAgent && (
            <Item label="User agent">
              <Code>
                <Matched part={parts.userAgent} />
              </Code>
            </Item>
          )}
          {parts.unseen.length > 0 && (
            <Item label="Not recorded">
              <Code>
                {parts.unseen.map((field) => (
                  <span key={field} className="mr-3">
                    {field}
                  </span>
                ))}
              </Code>
            </Item>
          )}
        </Section>

        <Section title="Decision">
          {event.action !== "blocked" && (
            <Item label="Result">{describeFuguAction(event.action).label}</Item>
          )}
          {event.rules.length > 0 && (
            <Item label="Matched">
              <ul className="space-y-2">
                {event.rules.map((rule, i) => (
                  <li key={i}>
                    <p className="text-foreground">
                      <AttackLabel
                        label={describeRule(rule.name) ?? rule.name}
                      />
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
          {profile && <Item label="Profile">{profile}</Item>}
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
        </Section>

        <div className="text-sm">
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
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
            {isAdminRole(currentUser.role) && !banning && (
              <button
                type="button"
                className="underline underline-offset-4 hover:text-primary max-md:min-h-11"
                onClick={() => setBanning(true)}
              >
                Ban this address
              </button>
            )}
            {isAdminRole(currentUser.role) && (
              <button
                type="button"
                className="text-destructive underline underline-offset-4 disabled:opacity-50 max-md:min-h-11"
                disabled={forget.isPending}
                onClick={() => void handleForget()}
              >
                {forget.isPending
                  ? "Deleting..."
                  : "Delete all from this address"}
              </button>
            )}
          </div>
          {banning && (
            <BanAddress
              key={`${event.serviceId} ${event.clientIp}`}
              serviceId={event.serviceId}
              serviceName={event.serviceName}
              address={event.clientIp}
              onDone={() => setBanning(false)}
            />
          )}
          {forget.error && (
            <p role="alert" className="mt-2 text-xs text-destructive">
              {failureMessage("delete the requests", forget.error)}
            </p>
          )}
        </div>

        <DialogFooter className="sm:items-center">
          {(event.country || event.asn) && (
            <span className="max-sm:text-center sm:mr-auto">
              <GeoCredit />
            </span>
          )}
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

/** The country and the network of an address, as far as the server knows them. */
function SourcePlace({ event }: { event: FuguEvent }) {
  if (!event.country && !event.asn) return null
  return (
    <p className="flex flex-wrap items-center gap-x-2 text-sm text-foreground">
      {event.country && (
        <>
          <Flag
            src={countryFlag(event.country)}
            alt=""
            width={18}
            height={12}
          />
          <span>{countryName(event.country)}</span>
        </>
      )}
      {event.asn && (
        <span className="wrap-anywhere text-muted-foreground">
          AS{event.asn} {event.asOwner}
        </span>
      )}
    </p>
  )
}

const STAMP: Record<FuguVerdict, string> = {
  banned: "border-destructive text-destructive",
  blocked: "border-[var(--tk-warn-fill)] text-[var(--tk-warn)]",
  allowed: "border-muted-foreground text-muted-foreground",
}

function VerdictStamp({ verdict }: { verdict: FuguVerdict }) {
  return (
    <p
      className={cn(
        "mt-1 shrink-0 -rotate-6 border-2 px-2 py-0.5 text-sm font-bold tracking-wider uppercase select-none sm:px-3 sm:text-base",
        STAMP[verdict]
      )}
    >
      {verdict}
    </p>
  )
}

function Section({
  title,
  children,
}: {
  title: string
  children: React.ReactNode
}) {
  return (
    <section className="space-y-3 border-t border-border pt-4 text-sm">
      <h3 className="font-medium text-foreground">{title}</h3>
      <dl className="space-y-3 sm:space-y-2">{children}</dl>
    </section>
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
    <div className="grid gap-x-4 gap-y-0.5 sm:grid-cols-[8.5rem_minmax(0,1fr)]">
      <dt className="text-xs leading-5 text-muted-foreground">{label}</dt>
      <dd className="min-w-0 text-foreground">{children}</dd>
    </div>
  )
}

function Code({ children }: { children: React.ReactNode }) {
  return (
    <p className="font-mono text-[13px] leading-5 wrap-anywhere whitespace-pre-wrap select-text">
      {children}
    </p>
  )
}

/** What a rule matched in stands out. */
function Matched({ part }: { part: RequestPart }) {
  return part.matched ? (
    <mark className="bg-destructive/15 box-decoration-clone px-0.5 text-foreground underline decoration-destructive underline-offset-4">
      {part.value || part.name}
    </mark>
  ) : (
    <span>{part.value}</span>
  )
}

"use client"

import * as React from "react"
import { EyeIcon } from "@phosphor-icons/react"

import { AttackLabel } from "@/components/fugu/attack-label"
import { BanAddress } from "@/components/fugu/ban-address"
import { AddressButton } from "@/components/fugu/address-dialog"
import { Section } from "@/components/fugu/details"
import { DetailItem } from "@/components/ui/detail-item"
import { GeoCredit } from "@/components/fugu/geo-credit"
import { Flag } from "@/components/ui/flag"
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
import { usePlatformData } from "@/context/platform-data-context"
import { useForgetFuguAddress, useFuguRepeats } from "@/hooks/use-fugu"
import { countryFlag, countryName, formatDateTime } from "@/lib/adapters"
import { copyToClipboard } from "@/lib/clipboard"
import { confirmAction } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import {
  attackKinds,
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
  credit = false,
  onClose,
}: {
  event: FuguEvent
  /** What the list with this event was chosen by. */
  filters: FuguEventFilters
  /** Lists the events that contain a text. */
  onSearch?: (text: string) => void
  /** For a page that does not credit DB-IP itself. */
  credit?: boolean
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
      <DialogContent className="max-h-[85svh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader className="flex-row items-start justify-between gap-4 pr-8 text-left">
          <div className="min-w-0 space-y-2">
            <DialogTitle className="flex items-center gap-2 text-lg leading-tight sm:text-xl">
              <EyeIcon className="size-4 shrink-0" />
              {attackKinds(event.rules)[0] ??
                describeFuguAction(event.action).label}
            </DialogTitle>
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

        <Section title="Source">
          <DetailItem label="Address">
            <AddressButton
              address={event.clientIp}
              className="font-mono text-[13px] wrap-anywhere decoration-current"
            />
          </DetailItem>
          {event.country && (
            <DetailItem label="Country">
              <span className="flex items-center gap-2">
                <Flag
                  src={countryFlag(event.country)}
                  alt=""
                  width={18}
                  height={12}
                />
                {countryName(event.country)}
              </span>
            </DetailItem>
          )}
          {event.asn && (
            <DetailItem label="Network">
              <span className="wrap-anywhere">
                AS{event.asn} {event.asOwner}
              </span>
            </DetailItem>
          )}
        </Section>

        <Section title="Request">
          <DetailItem label="Method">
            <Code>{event.method}</Code>
          </DetailItem>
          <DetailItem label="Host">
            <Code>{event.host}</Code>
          </DetailItem>
          <DetailItem label="Path">
            <Code>
              <Matched part={parts.path} />
            </Code>
          </DetailItem>
          {parts.query.length > 0 && (
            <DetailItem label="Query">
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
            </DetailItem>
          )}
          {parts.userAgent && (
            <DetailItem label="User agent">
              <Code>
                <Matched part={parts.userAgent} />
              </Code>
            </DetailItem>
          )}
          {parts.unseen.length > 0 && (
            <DetailItem label="Not recorded">
              <Code>
                {parts.unseen.map((field) => (
                  <span key={field} className="mr-3">
                    {field}
                  </span>
                ))}
              </Code>
            </DetailItem>
          )}
        </Section>

        <Section title="Decision">
          {event.action !== "blocked" && (
            <DetailItem label="Result">
              {describeFuguAction(event.action).label}
            </DetailItem>
          )}
          {event.rules.length > 0 && (
            <DetailItem label="Matched">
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
            </DetailItem>
          )}
          {profile && <DetailItem label="Profile">{profile}</DetailItem>}
          {event.engineMs !== undefined && (
            <DetailItem label="Check took">
              {event.engineMs < 1 ? "< 1 ms" : `${event.engineMs} ms`}
            </DetailItem>
          )}
          <DetailItem label="Code on the block page">
            <span className="font-mono text-[13px] wrap-anywhere select-all">
              {event.id}
            </span>
          </DetailItem>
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
          {credit && (event.country || event.asn) && (
            <span className="max-sm:text-center sm:mr-auto">
              <GeoCredit />
            </span>
          )}
          <Button
            type="button"
            variant="outline"

            className="max-sm:min-h-11"
            onClick={onClose}
          >
            Close
          </Button>
          <Button
            type="button"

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

"use client"

import * as React from "react"
import Link from "next/link"
import { FingerprintIcon } from "@phosphor-icons/react"

import { Section, SourcePlace } from "@/components/fugu/details"
import { DetailItem } from "@/components/ui/detail-item"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { LoadError } from "@/components/ui/load-error"
import { useFugu, useFuguAddress, useFuguReputation } from "@/hooks/use-fugu"
import { formatDateTime } from "@/lib/adapters"
import { cn } from "@/lib/utils"

const ELSEWHERE = [
  { name: "CrowdSec", url: "https://app.crowdsec.net/cti/" },
  { name: "AbuseIPDB", url: "https://www.abuseipdb.com/check/" },
  { name: "Shodan", url: "https://www.shodan.io/host/" },
]

/** An address that says who it is when clicked. */
export function AddressButton({
  address,
  className,
}: {
  address: string
  className?: string
}) {
  const [open, setOpen] = React.useState(false)
  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        className={cn(
          "text-left underline decoration-border underline-offset-4 select-text hover:text-primary hover:decoration-current",
          className
        )}
      >
        {address}
      </button>
      {open && (
        <AddressDialog address={address} onClose={() => setOpen(false)} />
      )}
    </>
  )
}

function AddressDialog({
  address,
  onClose,
}: {
  address: string
  onClose: () => void
}) {
  const query = useFuguAddress(address)
  const known = query.data
  const hasKey = useFugu().data?.ctiKey ?? false

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[85svh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2 font-mono text-lg leading-tight">
            <FingerprintIcon className="size-4 shrink-0" />
            <span className="wrap-anywhere select-all">{address}</span>
          </DialogTitle>
          {known && <SourcePlace place={known} />}
        </DialogHeader>

        <LoadError what="the address" query={query} />
        {query.isPending && (
          <p className="text-xs text-muted-foreground">Loading...</p>
        )}

        {known && (
          <Section title="On Your Services">
            <DetailItem label="Caught Requests">
              {known.events.toLocaleString()}
            </DetailItem>
            {known.services.length > 0 && (
              <DetailItem label="Services">
                <ul className="max-h-40 space-y-1 overflow-y-auto">
                  {known.services.map((service) => (
                    <li key={service.id}>
                      <Link
                        href={`/projects/${service.projectId}/services/${service.id}?tab=fugu`}
                        className="wrap-anywhere underline underline-offset-4 hover:text-primary"
                      >
                        {service.name}
                      </Link>{" "}
                      <span className="text-muted-foreground tabular-nums">
                        {service.events.toLocaleString()}
                      </span>
                    </li>
                  ))}
                </ul>
              </DetailItem>
            )}
            {known.firstSeen && (
              <DetailItem label="First Seen">
                {formatDateTime(known.firstSeen)}
              </DetailItem>
            )}
            {known.lastSeen && (
              <DetailItem label="Last Seen">
                {formatDateTime(known.lastSeen)}
              </DetailItem>
            )}
          </Section>
        )}

        {known?.public && hasKey && <Reputation address={address} />}

        {known?.public && (
          <p className="flex flex-wrap gap-x-4 gap-y-1 border-t border-border pt-4 text-sm">
            <span className="text-muted-foreground">Look up on</span>
            {ELSEWHERE.map(({ name, url }) => (
              <a
                key={name}
                href={url + encodeURIComponent(address)}
                target="_blank"
                rel="noopener noreferrer"
                className="underline underline-offset-4 hover:text-primary"
              >
                {name}
              </a>
            ))}
          </p>
        )}

        <DialogFooter>
          <Button
            type="button"
            variant="outline"

            className="max-sm:min-h-11"
            onClick={onClose}
          >
            Close
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

/** What others reported to CrowdSec. */
function Reputation({ address }: { address: string }) {
  const query = useFuguReputation(address)
  const { data } = query
  return (
    <>
      <LoadError what="the reputation" query={query} />
      {query.isPending && (
        <p className="text-xs text-muted-foreground">Asking CrowdSec...</p>
      )}
      {data && (
        <Section title="At CrowdSec">
          <DetailItem label="Reputation">
            <span
              className={cn(
                "capitalize",
                data.reputation === "malicious" && "text-destructive"
              )}
            >
              {data.reputation}
            </span>
          </DetailItem>
          {data.behaviors.length > 0 && (
            <DetailItem label="Reported For">
              {data.behaviors.join(", ")}
            </DetailItem>
          )}
          {data.tags.length > 0 && (
            <DetailItem label="Known As">{data.tags.join(", ")}</DetailItem>
          )}
          {data.lastSeen && (
            <DetailItem label="Last Reported">
              {formatDateTime(data.lastSeen)}
            </DetailItem>
          )}
        </Section>
      )}
    </>
  )
}

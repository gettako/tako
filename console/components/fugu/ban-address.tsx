"use client"

import * as React from "react"

import { Button } from "@/components/ui/button"
import { SearchableSelect } from "@/components/ui/searchable-select"
import { useSaveFuguRule } from "@/hooks/use-fugu"
import { failureMessage } from "@/lib/failure"
import { MANUAL_BANS } from "@/lib/fugu"
import { visitorNetwork } from "@/lib/fugu-rules"

/** Shuts an address out of all services. */
export function BanAddress({
  address,
  onDone,
}: {
  address: string
  onDone: () => void
}) {
  const [minutes, setMinutes] = React.useState(MANUAL_BANS[1].value)
  const ban = useSaveFuguRule()

  return (
    <div className="mt-3 space-y-3 border border-border p-3">
      <p className="text-xs text-muted-foreground">
        Refuses everything from {address}
        {address.includes(":") && " and its /64 network"} to all services in
        Block mode. That can be many people: an office, a mobile network, or
        every visitor if it belongs to a CDN such as Cloudflare.
      </p>
      <div className="flex flex-wrap items-center gap-2">
        <SearchableSelect
          aria-label="Ban for"
          value={minutes}
          onChange={setMinutes}
          options={MANUAL_BANS}
          disabled={ban.isPending}
          className="w-32"
        />
        <Button
          type="button"
          size="sm"
          variant="destructive"
          className="max-sm:min-h-11"
          disabled={ban.isPending}
          onClick={() =>
            ban.mutate(
              {
                name: `Ban ${address}`,
                action: "deny",
                enabled: true,
                any: [
                  [
                    {
                      field: "ip",
                      is: "in",
                      value: visitorNetwork(address),
                    },
                  ],
                ],
                minutes: Number(minutes),
              },
              { onSuccess: onDone }
            )
          }
        >
          {ban.isPending ? "Banning..." : "Ban"}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="max-sm:min-h-11"
          disabled={ban.isPending}
          onClick={onDone}
        >
          Cancel
        </Button>
      </div>
      {ban.error && (
        <p role="alert" className="text-xs text-destructive">
          {failureMessage("ban the address", ban.error)}
        </p>
      )}
    </div>
  )
}

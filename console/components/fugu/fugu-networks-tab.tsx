"use client"

import * as React from "react"

import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import { SearchableSelect } from "@/components/ui/searchable-select"
import { usePlatformData } from "@/context/platform-data-context"
import {
  useAddFuguNetwork,
  useFuguNetworks,
  useRemoveFuguNetwork,
} from "@/hooks/use-fugu"
import { failureMessage } from "@/lib/failure"
import { describeNetworkSize, MANUAL_BANS } from "@/lib/fugu"
import { formatSpan } from "@/lib/health-history"
import { isAdminRole } from "@/lib/roles"
import type { FuguNetwork } from "@/services/fugu.service"

const KINDS = {
  ban: {
    title: "Banned",
    description: "Refused by every service in Block mode.",
    add: "Ban",
    adding: "Banning...",
    remove: "Lift",
    removeLabel: "Lift the ban of",
    empty: "No address is banned from all services.",
  },
  allow: {
    title: "Always allowed",
    description: "Never checked or refused, by any service.",
    add: "Allow",
    adding: "Allowing...",
    remove: "Remove",
    removeLabel: "Remove",
    empty: "Add your own address, so that no ban locks you out.",
  },
} satisfies Record<FuguNetwork["kind"], object>

/** The addresses that count for all services. */
export function FuguNetworksTab() {
  const { currentUser } = usePlatformData()
  const query = useFuguNetworks()
  const canEdit = isAdminRole(currentUser.role)

  return (
    <>
      <LoadError what="the addresses" query={query} />
      {query.isPending && (
        <p className="border border-border bg-card p-5 text-xs text-muted-foreground">
          Loading...
        </p>
      )}
      {query.data && (
        <div className="grid items-start gap-6 lg:grid-cols-2">
          {(["ban", "allow"] as const).map((kind) => (
            <NetworksPanel
              key={kind}
              kind={kind}
              networks={query.data.filter((n) => n.kind === kind)}
              now={query.dataUpdatedAt}
              canEdit={canEdit}
            />
          ))}
        </div>
      )}
    </>
  )
}

function NetworksPanel({
  kind,
  networks,
  now,
  canEdit,
}: {
  kind: FuguNetwork["kind"]
  networks: FuguNetwork[]
  now: number
  canEdit: boolean
}) {
  const text = KINDS[kind]
  const [network, setNetwork] = React.useState("")
  const [minutes, setMinutes] = React.useState(MANUAL_BANS[1].value)
  const id = React.useId()
  const add = useAddFuguNetwork()
  const remove = useRemoveFuguNetwork()
  const size = describeNetworkSize(network, kind)

  return (
    <section
      aria-label={text.title}
      className="tk-enter min-w-0 space-y-5 border border-border bg-card p-5 sm:p-6"
    >
      <SettingsSectionHeader
        title={text.title}
        description={text.description}
      />
      {canEdit && (
        <form
          onSubmit={(e) => {
            e.preventDefault()
            add.mutate(
              {
                kind,
                network: network.trim(),
                minutes: kind === "ban" ? Number(minutes) : undefined,
              },
              { onSuccess: () => setNetwork("") }
            )
          }}
        >
          <Field>
            <FieldLabel htmlFor={id} className="text-xs">
              Address or network
            </FieldLabel>
            <div className="flex gap-2 max-sm:flex-wrap">
              <Input
                id={id}
                value={network}
                onChange={(e) => {
                  add.reset()
                  setNetwork(e.target.value)
                }}
                placeholder="203.0.113.0/24"
                spellCheck={false}
                autoComplete="off"
                aria-describedby={`${id}-size`}
                className="min-w-0 flex-1 font-mono max-sm:basis-full"
              />
              {kind === "ban" && (
                <SearchableSelect
                  aria-label="Ban for"
                  value={minutes}
                  onChange={setMinutes}
                  options={MANUAL_BANS}
                  disabled={add.isPending}
                  className="w-32 max-sm:flex-1"
                />
              )}
              <Button
                type="submit"
                variant={kind === "ban" ? "destructive" : "default"}
                disabled={!network.trim() || add.isPending}
                className="max-sm:min-h-11"
              >
                {add.isPending ? text.adding : text.add}
              </Button>
            </div>
            <FieldDescription
              id={`${id}-size`}
              aria-live="polite"
              className="text-xs tabular-nums empty:hidden"
            >
              {size}
            </FieldDescription>
            {add.error && (
              <p
                role="alert"
                className="text-xs wrap-anywhere text-destructive"
              >
                {failureMessage(
                  kind === "ban" ? "ban it" : "allow it",
                  add.error
                )}
              </p>
            )}
          </Field>
        </form>
      )}
      {remove.error && (
        <p role="alert" className="text-xs text-destructive">
          {failureMessage("remove it", remove.error)}
        </p>
      )}
      {networks.length === 0 ? (
        <p className="text-xs text-muted-foreground">{text.empty}</p>
      ) : (
        <ul className="-mx-5 -mb-5 max-h-96 divide-y divide-border overflow-y-auto border-t border-border sm:-mx-6 sm:-mb-6">
          {networks.map((entry) => {
            const name = entry.network.replace(
              /^([^:]+)\/32$|^(.+)\/128$/,
              "$1$2"
            )
            return (
              <li
                key={entry.id}
                className="flex items-center justify-between gap-3 px-5 py-2.5 text-xs sm:px-6"
              >
                <span className="min-w-0 flex-1 font-mono wrap-anywhere text-foreground">
                  {name}
                </span>
                {kind === "ban" && (
                  <span
                    title={`Since ${new Date(entry.since).toLocaleString()}`}
                    className="shrink-0 text-muted-foreground tabular-nums"
                  >
                    {entry.until
                      ? `${formatSpan(Math.max(Date.parse(entry.until) - now, 0))} left`
                      : "Permanent"}
                  </span>
                )}
                {canEdit && (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="max-sm:min-h-11"
                    aria-label={`${text.removeLabel} ${name}`}
                    disabled={remove.isPending}
                    onClick={() => remove.mutate(entry.id)}
                  >
                    {text.remove}
                  </Button>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}

"use client"

import { FloppyDiskIcon } from "@phosphor-icons/react"
import * as React from "react"

import { Field, FieldLabel } from "@/components/ui/field"
import { OpenPortsWarning } from "@/components/services/open-ports-warning"
import { ProxyAddressWarning } from "@/components/services/proxy-address-warning"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import { Segmented } from "@/components/ui/segmented"
import { useRateLimit, useSaveRateLimit } from "@/hooks/use-rate-limit"
import { failureMessage } from "@/lib/failure"
import type { RateLimit } from "@/services/rate-limit.service"
import type { ProjectService } from "@/types/platform"

const USUAL: RateLimit = { average: 50, burst: 100 }
const MAX = 100_000

export function RateLimitPanel({
  service,
  canEdit,
}: {
  service: ProjectService
  canEdit: boolean
}) {
  const query = useRateLimit(service.id)
  const save = useSaveRateLimit(service.id)
  // Only what was touched. The rest follows the server.
  const [edits, setEdits] = React.useState<{
    on?: boolean
    average?: string
    burst?: string
  }>({})

  if (!query.data) {
    return query.error ? (
      <LoadError what="the rate limit" query={query} />
    ) : null
  }

  const saved = query.data
  const shown = saved.average > 0 ? saved : USUAL
  const on = edits.on ?? saved.average > 0
  const average = edits.average ?? String(shown.average)
  const burst = edits.burst ?? String(shown.burst)
  const next: RateLimit = on
    ? { average: Number(average), burst: Number(burst) }
    : { average: 0, burst: 0 }
  const dirty = next.average !== saved.average || next.burst !== saved.burst
  const locked = !canEdit || save.isPending

  const edit = (change: typeof edits) => {
    save.reset()
    setEdits((now) => ({ ...now, ...change }))
  }

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        if (dirty && !locked) {
          save.mutate(next, { onSuccess: () => setEdits({}) })
        }
      }}
      className="tk-enter mt-6 space-y-6 border border-border bg-card p-5 sm:p-6"
    >
      <SettingsSectionHeader
        title="Rate Limit"
        action={
          canEdit && (
            <Button
              type="submit"
              variant="outline"

              disabled={!dirty || locked}
              className="max-sm:min-h-11 max-sm:w-full"
            >
              <FloppyDiskIcon />
              {save.isPending ? "Saving..." : "Save"}
            </Button>
          )
        }
      />

      {save.error && (
        <p role="alert" className="text-xs wrap-anywhere text-destructive">
          {failureMessage("save the rate limit", save.error)}
        </p>
      )}

      <Segmented
        label="Rate limit"
        options={[
          { id: "off", label: "Off" },
          { id: "on", label: "On" },
        ]}
        value={on ? "on" : "off"}
        onChange={(id) => edit({ on: id === "on" })}
        disabled={locked}
        className="w-full sm:w-fit max-sm:[&_button]:min-h-11"
      />

      {on && (
        <>
          <OpenPortsWarning
            ports={service.openPorts ?? []}
            without="this limit"
          />
          <ProxyAddressWarning service={service} kind="rate-limit" />
          <div className="grid max-w-md grid-cols-2 gap-4">
            <NumberField
              label="Requests per second"
              value={average}
              onChange={(value) => edit({ average: value })}
              disabled={locked}
            />
            <NumberField
              label="Burst"
              value={burst}
              onChange={(value) => edit({ burst: value })}
              disabled={locked}
            />
          </div>
          <p className="max-w-prose text-xs text-muted-foreground">
            Counted for each address that connects to Traefik.
          </p>
        </>
      )}
    </form>
  )
}

function NumberField({
  label,
  value,
  onChange,
  disabled,
}: {
  label: string
  value: string
  onChange: (value: string) => void
  disabled: boolean
}) {
  const id = React.useId()
  return (
    <Field className="justify-end">
      <FieldLabel htmlFor={id} className="text-xs">
        {label}
      </FieldLabel>
      <Input
        id={id}
        type="number"
        inputMode="numeric"
        min={1}
        max={MAX}
        step={1}
        required
        value={value}
        onChange={(e) => onChange(e.target.value)}
        disabled={disabled}
        className="font-mono"
      />
    </Field>
  )
}

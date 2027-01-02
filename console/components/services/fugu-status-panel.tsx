"use client"

import * as React from "react"
import {
  CheckCircleIcon,
  CircleNotchIcon,
  EyeIcon,
  GearIcon,
  ShieldCheckIcon,
  WarningIcon,
} from "@phosphor-icons/react"

import { FuguImpactDialog } from "@/components/services/fugu-impact-dialog"
import { OpenPortsWarning } from "@/components/services/open-ports-warning"
import { ProxyAddressWarning } from "@/components/services/proxy-address-warning"
import { Button } from "@/components/ui/button"
import { useSaveServiceFugu, useTestServiceFugu } from "@/hooks/use-fugu"
import { confirmAction } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import {
  describeApplying,
  describeChecks,
  describeFuguTest,
  FUGU_MODES,
  FUGU_PROFILES,
  fuguSettings,
} from "@/lib/fugu"
import { cn } from "@/lib/utils"
import type { FuguSampleResult, ServiceFugu } from "@/services/fugu.service"
import type { ProjectService } from "@/types/platform"

const SAMPLES: Record<
  FuguSampleResult["name"],
  { label: string; request: string }
> = {
  known_hole: { label: "Known hole", request: "/.env" },
  sql_injection: { label: "SQL injection", request: "?id=1' OR '1'='1" },
  cross_site_scripting: {
    label: "Cross-site scripting",
    request: "?q=<script>alert(1)</script>",
  },
}

const RESULTS: Record<
  FuguSampleResult["result"],
  { label: string; className: string }
> = {
  blocked: { label: "Blocked", className: "text-[var(--tk-ok)]" },
  caught: { label: "Caught, let in", className: "text-foreground" },
  expected: {
    label: "Let in, as expected",
    className: "text-muted-foreground",
  },
  missed: { label: "Not caught", className: "text-destructive" },
  untested: { label: "Not tested", className: "text-[var(--tk-warn)]" },
}

/** How Fugu protects the service, and a test that sends it harmless sample attacks. */
export function FuguStatusPanel({
  service,
  saved,
  canEdit,
  onOpenSettings,
}: {
  service: ProjectService
  saved: ServiceFugu
  canEdit: boolean
  onOpenSettings: () => void
}) {
  const test = useTestServiceFugu(service.id)
  const save = useSaveServiceFugu(service.id)
  const [isPreviewing, setIsPreviewing] = React.useState(false)
  // In Monitor, Strict blocks nothing either, so only Block needs a preview there.
  const stricter =
    saved.mode === "monitor"
      ? "Block"
      : saved.mode === "block" && saved.profile === "standard"
        ? "Strict"
        : undefined
  // A result says nothing about other settings.
  const result =
    test.data?.mode === saved.mode && test.data.profile === saved.profile
      ? test.data
      : undefined
  const verdict = result && describeFuguTest(result)
  const mode = FUGU_MODES.find(({ id }) => id === saved.mode)

  const handleStrict = async () => {
    const confirmed = await confirmAction({
      title: "Use Strict?",
      description:
        "It also stops SQL injection and cross-site scripting. It uses more memory and CPU, and takes more honest requests for attacks.",
      label: "Use Strict",
    })
    if (confirmed) save.mutate({ ...fuguSettings(saved), profile: "strict" })
  }

  return (
    <section aria-label="Protection" className="space-y-3">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="space-y-0.5">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-sm font-semibold text-foreground">
              {saved.mode === "off"
                ? "Off"
                : `${mode?.label}, ${FUGU_PROFILES[saved.profile].label}`}
            </h2>
            {saved.node.applying && (
              <output className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <CircleNotchIcon
                  aria-hidden="true"
                  className="size-3.5 animate-spin"
                />
                {describeApplying(saved.node)}
              </output>
            )}
          </div>
          <p className="text-xs text-muted-foreground tabular-nums">
            {saved.checks ? describeChecks(saved.checks) : mode?.hint}
          </p>
        </div>
        <div className="flex shrink-0 flex-wrap items-center gap-2">
          {stricter && (
            <Button
              type="button"
              variant="outline"
              className="max-sm:min-h-11 max-sm:flex-1"
              onClick={() => setIsPreviewing(true)}
            >
              <EyeIcon />
              Preview {stricter}
            </Button>
          )}
          {canEdit && saved.mode !== "off" && (
            <Button
              type="button"
              variant="outline"
              className="max-sm:min-h-11 max-sm:flex-1"
              title="Sends three harmless sample attacks. No attack figure, report or ban counts them."
              disabled={saved.node.applying || test.isPending}
              onClick={() => test.mutate()}
            >
              {test.isPending ? (
                <CircleNotchIcon className="animate-spin" />
              ) : (
                <ShieldCheckIcon />
              )}
              {test.isPending ? "Testing..." : "Test Protection"}
            </Button>
          )}
          <Button
            type="button"
            variant="outline"
            className="max-sm:min-h-11 max-sm:flex-1"
            onClick={onOpenSettings}
          >
            <GearIcon />
            Settings
          </Button>
        </div>
      </div>

      {saved.mode !== "off" && (
        <OpenPortsWarning ports={service.openPorts ?? []} without="Fugu" />
      )}
      {saved.mode === "block" && saved.ban && (
        <ProxyAddressWarning service={service} kind="fugu" />
      )}
      {test.error && (
        <p role="alert" className="text-xs wrap-anywhere text-destructive">
          {failureMessage("test the protection", test.error)}
        </p>
      )}
      {save.error && (
        <p role="alert" className="text-xs wrap-anywhere text-destructive">
          {failureMessage("save the Fugu settings", save.error)}
        </p>
      )}

      {isPreviewing && stricter && (
        <FuguImpactDialog
          serviceId={service.id}
          saved={saved}
          canEdit={canEdit}
          onClose={() => setIsPreviewing(false)}
        />
      )}

      {result && verdict && (
        <div className="tk-enter space-y-5 border border-border bg-card p-5 sm:p-6">
          <output className="flex gap-2 text-sm wrap-anywhere text-foreground">
            {verdict.ok ? (
              <CheckCircleIcon
                aria-hidden="true"
                className="mt-0.5 size-4 shrink-0 text-[var(--tk-ok)]"
              />
            ) : (
              <WarningIcon
                aria-hidden="true"
                className="mt-0.5 size-4 shrink-0 text-[var(--tk-warn)]"
              />
            )}
            {verdict.text}
          </output>
          <ul className="divide-y divide-border border-y border-border text-xs">
            {result.samples.map((sample) => (
              <li
                key={sample.name}
                className="grid gap-x-4 gap-y-1 py-2.5 sm:grid-cols-[10rem_minmax(0,1fr)_auto]"
              >
                <span className="text-foreground">
                  {SAMPLES[sample.name].label}
                </span>
                <span className="font-mono wrap-anywhere text-muted-foreground">
                  {SAMPLES[sample.name].request}
                </span>
                <span
                  className={cn(
                    "font-medium",
                    RESULTS[sample.result].className
                  )}
                >
                  {RESULTS[sample.result].label}
                </span>
                {sample.reason && (
                  <span className="wrap-anywhere text-muted-foreground sm:col-span-2 sm:col-start-2">
                    {sample.reason}
                  </span>
                )}
              </li>
            ))}
          </ul>
          {result.samples.some((sample) => sample.result === "expected") && (
            <div className="flex flex-col gap-3 text-xs text-muted-foreground sm:flex-row sm:items-center sm:justify-between">
              <p>
                Standard does not look for SQL injection and cross-site
                scripting. Strict does.
              </p>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="shrink-0 max-sm:min-h-11"
                disabled={save.isPending}
                onClick={() => void handleStrict()}
              >
                Use Strict
              </Button>
            </div>
          )}
        </div>
      )}
    </section>
  )
}

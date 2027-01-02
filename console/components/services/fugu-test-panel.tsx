"use client"

import {
  CheckCircleIcon,
  CircleNotchIcon,
  ShieldCheckIcon,
  WarningIcon,
} from "@phosphor-icons/react"

import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import { useSaveServiceFugu, useTestServiceFugu } from "@/hooks/use-fugu"
import { confirmAction } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import { describeFuguTest, fuguSettings } from "@/lib/fugu"
import { cn } from "@/lib/utils"
import type { FuguSampleResult, ServiceFugu } from "@/services/fugu.service"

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

/** Sends harmless sample attacks to the service and shows what Fugu did with them. */
export function FuguTestPanel({
  serviceId,
  saved,
}: {
  serviceId: string
  saved: ServiceFugu
}) {
  const test = useTestServiceFugu(serviceId)
  const save = useSaveServiceFugu(serviceId)
  // A result says nothing about other settings.
  const result =
    test.data?.mode === saved.mode && test.data.profile === saved.profile
      ? test.data
      : undefined
  const verdict = result && describeFuguTest(result)
  const why =
    saved.mode === "off"
      ? "Fugu is off for this service. Save Monitor or Block first."
      : saved.node.applying
        ? "The last change is still on its way to the node."
        : undefined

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
    <section
      aria-label="Protection Test"
      className="tk-enter space-y-5 border border-border bg-card p-5 sm:p-6"
    >
      <SettingsSectionHeader
        title="Protection Test"
        description={
          why ??
          "Sends three harmless sample attacks. No attack figure, report or ban counts them."
        }
        action={
          <Button
            type="button"
            variant="outline"
            className="max-sm:min-h-11 max-sm:w-full"
            disabled={why !== undefined || test.isPending}
            onClick={() => test.mutate()}
          >
            {test.isPending ? (
              <CircleNotchIcon className="animate-spin" />
            ) : (
              <ShieldCheckIcon />
            )}
            {test.isPending ? "Testing..." : "Test Protection"}
          </Button>
        }
      />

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

      {result && verdict && (
        <>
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
        </>
      )}
    </section>
  )
}

"use client"

import * as React from "react"
import {
  CheckIcon,
  CircleNotchIcon,
  FloppyDiskIcon,
  WarningIcon,
} from "@phosphor-icons/react"

import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Checkbox } from "@/components/ui/checkbox"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { usePlatformData } from "@/context/platform-data-context"
import { useAlerts, useSaveAlertRules } from "@/hooks/use-settings"
import { useSaveTakoProSettings, useTakoPro } from "@/hooks/use-tako-pro"
import { formatRelativeTime } from "@/lib/adapters"
import { ALERT_NAMES } from "@/lib/alerts"
import type { ApiAlertRule, ApiAlertRuleStatus } from "@/lib/api"
import { isAdminRole } from "@/lib/roles"
import { hasFeature } from "@/lib/tako-pro"
import type { TakoProSettings } from "@/services/tako-pro.service"

/** Tako Pro sends these itself and keeps their settings. */
const PRO_ALERTS = [
  { key: "weeklyOff", name: "Summary of the week, every Monday" },
  { key: "slowOff", name: "Service on a status page is slow" },
] as const

function NumberInput({
  label,
  unit,
  value,
  max,
  onChange,
}: {
  label: string
  unit: string
  value: number
  max: number
  onChange: (value: number) => void
}) {
  return (
    <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
      <span className="sr-only">{label}</span>
      <Input
        size="sm"
        type="number"
        min={1}
        max={max}
        required
        value={value || ""}
        onChange={(e) => onChange(e.target.valueAsNumber || 0)}
        className="w-18 font-mono"
      />
      {unit}
    </label>
  )
}

function lastFired(rule: ApiAlertRuleStatus): string {
  if (rule.firing.length > 0) return `Firing: ${rule.firing.join(", ")}`
  return rule.lastFiredAt
    ? `Last fired ${formatRelativeTime(rule.lastFiredAt).toLowerCase()}, ${rule.lastTarget}`
    : "Never fired"
}

export function AlertRulesSection({
  notificationsEnabled,
}: {
  notificationsEnabled: boolean
}) {
  const { data, isPending } = useAlerts({ poll: true })
  const save = useSaveAlertRules()
  const [edits, setEdits] = React.useState<
    Partial<Record<ApiAlertRule["id"], Partial<ApiAlertRule>>>
  >({})

  const rules = (data?.rules ?? []).map((rule) => ({
    ...rule,
    ...edits[rule.id],
  }))
  const { status } = useTakoPro().data ?? {}
  const savePro = useSaveTakoProSettings()
  const [proEdits, setProEdits] = React.useState<
    Partial<Pick<TakoProSettings, "weeklyOff" | "slowOff">>
  >({})
  const proAlerts =
    isAdminRole(usePlatformData().currentUser.role) && status?.pro
      ? PRO_ALERTS.filter(
          ({ key }) => key !== "slowOff" || hasFeature(status, "slow-alerts")
        ).map(({ key, name }) => ({
          key,
          name,
          enabled: !(proEdits[key] ?? status[key]),
        }))
      : []
  const error = save.error ?? savePro.error
  const isSaving = save.isPending || savePro.isPending
  const isSaved = save.isSuccess && !isSaving && !error

  const edit = (id: ApiAlertRule["id"], change: Partial<ApiAlertRule>) => {
    save.reset()
    setEdits((prev) => ({ ...prev, [id]: { ...prev[id], ...change } }))
  }

  const handleSave = (e: React.FormEvent) => {
    e.preventDefault()
    save.mutate(
      rules.map(({ id, enabled, threshold, minutes }) => ({
        id,
        enabled,
        threshold,
        minutes,
      })),
      { onSuccess: () => setEdits({}) }
    )
    if (Object.keys(proEdits).length > 0) {
      savePro.mutate(proEdits, { onSuccess: () => setProEdits({}) })
    }
  }

  return (
    <div className="tk-enter space-y-5 border border-border bg-card p-5 sm:p-6">
      <SettingsSectionHeader icon={WarningIcon} title="Alert Rules" />

      {!notificationsEnabled && (
        <p className="text-xs text-amber-700 dark:text-amber-500">
          Notifications are off, so alerts are only shown in the console.
        </p>
      )}
      {data?.deliveryFailures.map((failure) => (
        <p
          key={failure.channel}
          role="alert"
          className="text-xs text-destructive"
        >
          {failure.channel} did not take &ldquo;{failure.title}&rdquo;{" "}
          {formatRelativeTime(failure.failedAt).toLowerCase()}: {failure.error}
        </p>
      ))}

      {data ? (
        <form onSubmit={handleSave} className="space-y-4">
          <ul className="-mt-3 divide-y divide-border border-b border-border">
            {rules.map((rule) => (
              <li
                key={rule.id}
                className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3"
              >
                <label className="flex min-w-52 flex-1 cursor-pointer items-start gap-3">
                  <Checkbox
                    checked={rule.enabled}
                    onChange={(e) =>
                      edit(rule.id, { enabled: e.target.checked })
                    }
                    className="mt-0.5"
                  />
                  <span>
                    <span className="block text-xs font-semibold text-foreground">
                      {ALERT_NAMES[rule.id]}
                    </span>
                    <span
                      className={
                        rule.firing.length > 0
                          ? "text-xs text-destructive"
                          : "text-xs text-muted-foreground"
                      }
                    >
                      {lastFired(rule)}
                    </span>
                  </span>
                </label>
                {rule.threshold !== undefined && (
                  <NumberInput
                    label={`${ALERT_NAMES[rule.id]}: threshold in percent`}
                    unit="%"
                    max={100}
                    value={rule.threshold}
                    onChange={(threshold) => edit(rule.id, { threshold })}
                  />
                )}
                {rule.minutes !== undefined && (
                  <NumberInput
                    label={`${ALERT_NAMES[rule.id]}: minutes before it fires`}
                    unit="minutes"
                    max={1440}
                    value={rule.minutes}
                    onChange={(minutes) => edit(rule.id, { minutes })}
                  />
                )}
              </li>
            ))}
            {proAlerts.map(({ key, name, enabled }) => (
              <li key={key} className="py-3">
                <label className="flex cursor-pointer items-start gap-3 text-xs font-semibold text-foreground">
                  <Checkbox
                    checked={enabled}
                    onChange={(e) => {
                      save.reset()
                      savePro.reset()
                      setProEdits((prev) => ({
                        ...prev,
                        [key]: !e.target.checked,
                      }))
                    }}
                  />
                  {name}
                </label>
              </li>
            ))}
          </ul>
          {error && (
            <p role="alert" className="text-xs text-destructive">
              {error.message}
            </p>
          )}
          <div className="flex justify-end">
            <Button type="submit" disabled={isSaving}>
              {isSaving ? (
                <CircleNotchIcon className="animate-spin" />
              ) : isSaved ? (
                <CheckIcon />
              ) : (
                <FloppyDiskIcon />
              )}
              {isSaved ? "Alert Rules Saved" : "Save Alert Rules"}
            </Button>
          </div>
        </form>
      ) : (
        <p className="text-xs text-muted-foreground">
          {isPending ? "Loading..." : "The alert rules could not be read."}
        </p>
      )}
    </div>
  )
}

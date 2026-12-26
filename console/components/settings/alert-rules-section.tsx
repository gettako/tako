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
import { useAlerts, useSaveAlertRules } from "@/hooks/use-settings"
import { formatRelativeTime } from "@/lib/adapters"
import type { ApiAlertRule, ApiAlertRuleStatus } from "@/lib/api"

const RULE_NAMES: Record<ApiAlertRule["id"], string> = {
  node_disk: "Node disk is full",
  node_memory: "Node memory is full",
  node_offline: "Node is offline",
  service_down: "Service is down",
  backup_failed: "Backup failed",
  backup_overdue: "Backup is overdue",
}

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
  const { data, isPending } = useAlerts()
  const save = useSaveAlertRules()
  const [edits, setEdits] = React.useState<
    Partial<Record<ApiAlertRule["id"], Partial<ApiAlertRule>>>
  >({})

  const rules = (data?.rules ?? []).map((rule) => ({
    ...rule,
    ...edits[rule.id],
  }))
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
  }

  return (
    <div className="tk-enter space-y-5 border border-border bg-card p-5 sm:p-6">
      <SettingsSectionHeader icon={WarningIcon} title="Alert Rules" />

      {!notificationsEnabled && (
        <p className="text-xs text-amber-700 dark:text-amber-500">
          Notifications are off, so alerts are only shown here.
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
                      {RULE_NAMES[rule.id]}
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
                    label={`${RULE_NAMES[rule.id]}: threshold in percent`}
                    unit="%"
                    max={100}
                    value={rule.threshold}
                    onChange={(threshold) => edit(rule.id, { threshold })}
                  />
                )}
                {rule.minutes !== undefined && (
                  <NumberInput
                    label={`${RULE_NAMES[rule.id]}: minutes before it fires`}
                    unit="minutes"
                    max={1440}
                    value={rule.minutes}
                    onChange={(minutes) => edit(rule.id, { minutes })}
                  />
                )}
              </li>
            ))}
          </ul>
          {save.error && (
            <p role="alert" className="text-xs text-destructive">
              {save.error.message}
            </p>
          )}
          <div className="flex justify-end">
            <Button
              type="submit"
              size="sm"
              disabled={save.isPending}
              className="gap-1.5 text-xs"
            >
              {save.isPending ? (
                <CircleNotchIcon className="size-3 animate-spin" />
              ) : save.isSuccess ? (
                <CheckIcon className="size-3" />
              ) : (
                <FloppyDiskIcon className="size-3" />
              )}
              {save.isSuccess ? "Alert Rules Saved" : "Save Alert Rules"}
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

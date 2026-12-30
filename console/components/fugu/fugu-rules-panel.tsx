"use client"

import * as React from "react"
import {
  PauseIcon,
  PencilSimpleIcon,
  PlayIcon,
  PlusIcon,
  ShieldCheckIcon,
  TrashIcon,
} from "@phosphor-icons/react"

import { RuleDialog } from "@/components/fugu/rule-dialog"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import { EmptyState } from "@/components/ui/empty-state"
import { LoadError } from "@/components/ui/load-error"
import { usePlatformData } from "@/context/platform-data-context"
import {
  useDeleteFuguRule,
  useFuguRules,
  useSaveFuguRule,
} from "@/hooks/use-fugu"
import { formatRelativeTime } from "@/lib/adapters"
import { confirmAction } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import { describeCondition } from "@/lib/fugu-rules"
import { formatSpan } from "@/lib/health-history"
import { isAdminRole } from "@/lib/roles"
import { cn } from "@/lib/utils"
import type { FuguOwnRule } from "@/services/fugu.service"

const ACTIONS = {
  allow: { label: "Allow", dot: "bg-emerald-500" },
  watch: { label: "Allow, log attacks", dot: "bg-emerald-500" },
  deny: { label: "Deny", dot: "bg-destructive" },
} satisfies Record<FuguOwnRule["action"], object>

function afterDeletion(rule: FuguOwnRule, where: string): string {
  if (!rule.enabled || rule.idle)
    return "It has no effect now, so nothing changes for visitors."
  const [first, ...more] = rule.any.map((group) =>
    group.map(describeCondition).join(" and ")
  )
  const does = rule.action === "deny" ? "denies" : "makes an exception for"
  return `${where} no longer ${rule.serviceId ? does : does.replace(/s\b/, "")} requests where ${first}${more.length > 0 ? `, or ${more.length} more` : ""}.`
}

/** The rules of the operator: all of them, or those that count for one service. */
export function FuguRulesPanel({ serviceId }: { serviceId?: string }) {
  const { currentUser, services } = usePlatformData()
  const canEdit = isAdminRole(currentUser.role)
  const query = useFuguRules()
  const save = useSaveFuguRule()
  const remove = useDeleteFuguRule()
  const [editing, setEditing] = React.useState<FuguOwnRule | "new" | null>(null)
  const all = query.data ?? []
  const rules = all.filter(
    (rule) => !serviceId || !rule.serviceId || rule.serviceId === serviceId
  )
  const busy = save.isPending || remove.isPending

  const serviceName = (rule: FuguOwnRule) =>
    rule.serviceId
      ? services.find((s) => s.id === rule.serviceId)?.name
      : "All services"

  const handleDelete = async (rule: FuguOwnRule) => {
    const confirmed = await confirmAction({
      title: `Delete ${rule.name}?`,
      description: afterDeletion(rule, serviceName(rule) ?? "The service"),
      label: "Delete Rule",
      destructive: true,
    })
    if (confirmed) remove.mutate(rule.id)
  }

  return (
    <section
      aria-label="Rules"
      className="tk-enter min-w-0 space-y-5 border border-border bg-card p-5 sm:p-6"
    >
      <SettingsSectionHeader
        title="Rules"
        description="The first one that matches decides, before CrowdSec does."
        action={
          canEdit && (
            <Button
              type="button"
              className="max-sm:min-h-11 max-sm:w-full"
              disabled={!query.data}
              onClick={() => setEditing("new")}
            >
              <PlusIcon />
              Add Rule
            </Button>
          )
        }
      />
      <LoadError what="the rules" query={query} />
      {(save.error ?? remove.error) && (
        <p role="alert" className="text-xs wrap-anywhere text-destructive">
          {failureMessage("change the rule", save.error ?? remove.error)}
        </p>
      )}
      {query.isPending && (
        <p className="text-xs text-muted-foreground">Loading...</p>
      )}
      {query.data && rules.length === 0 && (
        <EmptyState
          className="border-0 sm:p-8"
          icon={ShieldCheckIcon}
          title="No rules yet"
          description="Allow or deny requests by address, path, host and more."
          actionLabel={canEdit ? "Add First Rule" : undefined}
          actionIcon={PlusIcon}
          onAction={() => setEditing("new")}
        />
      )}
      {rules.length > 0 && (
        <div
          data-slot="panel-table"
          className="-mx-5 -mb-5 overflow-x-auto sm:-mx-6 sm:-mb-6"
        >
          <table className="table-bleed w-full text-left text-xs">
            <thead className="border-b border-border tk-label text-muted-foreground">
              <tr>
                <th className="hidden px-4 py-3 sm:table-cell">Order</th>
                <th className="px-4 py-3">Rule</th>
                <th className="hidden px-4 py-3 sm:table-cell">Action</th>
                {!serviceId && (
                  <th className="hidden px-4 py-3 md:table-cell">Service</th>
                )}
                <th className="hidden px-4 py-3 md:table-cell">Ends</th>
                {canEdit && (
                  <th className="px-4 py-3">
                    <span className="sr-only">Actions</span>
                  </th>
                )}
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {rules.map((rule) => (
                <tr
                  key={rule.id}
                  className="align-top transition-colors hover:bg-muted/20"
                >
                  <td className="hidden px-4 py-3 text-muted-foreground tabular-nums sm:table-cell">
                    {all.indexOf(rule) + 1}
                  </td>
                  <td className="px-4 py-3 max-sm:w-full">
                    <span
                      className={cn(
                        "font-medium wrap-anywhere",
                        rule.enabled
                          ? "text-foreground"
                          : "text-muted-foreground"
                      )}
                    >
                      {rule.name}
                      {!rule.enabled && " (off)"}
                    </span>
                    <Conditions rule={rule} />
                    {rule.lastMatch && (
                      <p className="mt-1.5 text-muted-foreground tabular-nums">
                        Matched {rule.matches.toLocaleString("en-US")}{" "}
                        {rule.matches === 1 ? "time" : "times"}, last{" "}
                        {formatRelativeTime(rule.lastMatch).toLowerCase()}
                      </p>
                    )}
                    {rule.idle && (
                      <p className="mt-1.5 text-amber-700 dark:text-amber-400">
                        Denies nothing: {rule.idle}
                      </p>
                    )}
                    <Action
                      action={rule.action}
                      className="mt-1.5 flex sm:hidden"
                    />
                  </td>
                  <td className="hidden px-4 py-3 whitespace-nowrap sm:table-cell">
                    <Action action={rule.action} />
                  </td>
                  {!serviceId && (
                    <td className="hidden px-4 py-3 text-muted-foreground md:table-cell">
                      {serviceName(rule)}
                    </td>
                  )}
                  <td className="hidden px-4 py-3 whitespace-nowrap text-muted-foreground tabular-nums md:table-cell">
                    {rule.until
                      ? `In ${formatSpan(Math.max(Date.parse(rule.until) - query.dataUpdatedAt, 0))}`
                      : "Never"}
                  </td>
                  {canEdit && (
                    <td className="px-4 py-3">
                      <div className="flex items-center justify-end sm:gap-1.5">
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          className="text-muted-foreground hover:text-foreground"
                          title={rule.enabled ? "Switch Off" : "Switch On"}
                          aria-label={`${rule.enabled ? "Switch Off" : "Switch On"} ${rule.name}`}
                          disabled={busy}
                          onClick={() => {
                            const {
                              since: _since,
                              until: _until,
                              idle: _idle,
                              matches: _matches,
                              lastMatch: _lastMatch,
                              ...kept
                            } = rule
                            save.mutate({ ...kept, enabled: !rule.enabled })
                          }}
                        >
                          {rule.enabled ? <PauseIcon /> : <PlayIcon />}
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          className="text-muted-foreground hover:text-foreground"
                          title="Edit"
                          aria-label={`Edit ${rule.name}`}
                          disabled={busy}
                          onClick={() => setEditing(rule)}
                        >
                          <PencilSimpleIcon />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          className="text-muted-foreground hover:text-destructive"
                          title="Delete"
                          aria-label={`Delete ${rule.name}`}
                          disabled={busy}
                          onClick={() => void handleDelete(rule)}
                        >
                          <TrashIcon />
                        </Button>
                      </div>
                    </td>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {editing && (
        <RuleDialog
          rule={editing === "new" ? undefined : editing}
          rules={all}
          serviceId={serviceId}
          onClose={() => setEditing(null)}
        />
      )}
    </section>
  )
}

function Action({
  action,
  className,
}: {
  action: FuguOwnRule["action"]
  className?: string
}) {
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 text-foreground",
        className
      )}
    >
      <span className={cn("size-1.5", ACTIONS[action].dot)} />
      {ACTIONS[action].label}
    </span>
  )
}

/** A longer list opens in the dialog. */
const SHOWN_GROUPS = 5

function Conditions({ rule: { any } }: { rule: FuguOwnRule }) {
  return (
    <ul className="mt-1 space-y-0.5 wrap-anywhere text-muted-foreground">
      {any.slice(0, SHOWN_GROUPS).map((group, i) => (
        // The list is only ever replaced as a whole.
        // oxlint-disable-next-line react/no-array-index-key
        <li key={i}>
          {i > 0 && "or "}
          {group.map(describeCondition).join(" and ")}
        </li>
      ))}
      {any.length > SHOWN_GROUPS && (
        <li>or {any.length - SHOWN_GROUPS} more</li>
      )}
    </ul>
  )
}

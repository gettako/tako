"use client"

import * as React from "react"
import Link from "next/link"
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
import {
  RowActions,
  type Action as RowAction,
} from "@/components/ui/actions-menu"
import { Button } from "@/components/ui/button"
import { EmptyState } from "@/components/ui/empty-state"
import { LoadError } from "@/components/ui/load-error"
import { Segmented } from "@/components/ui/segmented"
import {
  SortableGroup,
  SortableHandle,
  SortableItem,
} from "@/components/ui/sortable"
import { usePlatformData } from "@/context/platform-data-context"
import {
  useDeleteFuguRule,
  useFuguRules,
  useOrderFuguRules,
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

const FILTERS = [
  { id: "all", label: "All" },
  { id: "allow", label: "Allow" },
  { id: "deny", label: "Deny" },
] as const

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
  const order = useOrderFuguRules()
  const [editing, setEditing] = React.useState<FuguOwnRule | "new" | null>(null)
  const [filter, setFilter] =
    React.useState<(typeof FILTERS)[number]["id"]>("all")
  const all = query.data ?? []
  const ids = all.map((rule) => rule.id)
  const own = all.filter(
    (rule) => !serviceId || !rule.serviceId || rule.serviceId === serviceId
  )
  const rules = own.filter(
    ({ action }) =>
      filter === "all" || (action === "deny") === (filter === "deny")
  )
  const busy = save.isPending || remove.isPending || order.isPending
  const failed = [
    { action: "change the rule", error: save.error ?? remove.error },
    { action: "change the order", error: order.error },
  ].find(({ error }) => error)
  // Rules that are not in sight would move too.
  const canMove = canEdit && !serviceId
  const isPartial = rules.length < all.length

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
    if (confirmed) change(() => remove.mutate(rule.id))
  }

  /** Only the last change can have failed. */
  const change = (start: () => void) => {
    save.reset()
    remove.reset()
    order.reset()
    start()
  }

  const timeLeft = (rule: FuguOwnRule) =>
    rule.until &&
    formatSpan(Math.max(Date.parse(rule.until) - query.dataUpdatedAt, 0))

  const actionsOf = (rule: FuguOwnRule): RowAction[] => [
    {
      label: "Edit",
      icon: PencilSimpleIcon,
      disabled: busy,
      onClick: () => setEditing(rule),
    },
    {
      label: rule.enabled ? "Switch Off" : "Switch On",
      icon: rule.enabled ? PauseIcon : PlayIcon,
      disabled: busy,
      onClick: () => {
        const {
          since: _since,
          until: _until,
          idle: _idle,
          matches: _matches,
          lastMatch: _lastMatch,
          ...kept
        } = rule
        change(() => save.mutate({ ...kept, enabled: !rule.enabled }))
      },
    },
    {
      label: "Delete",
      icon: TrashIcon,
      destructive: true,
      disabled: busy,
      onClick: () => void handleDelete(rule),
    },
  ]

  return (
    <section
      aria-label="Rules"
      className="tk-enter min-w-0 space-y-5 border border-border bg-card p-5 sm:p-6"
    >
      <SettingsSectionHeader
        title="Rules"
        description="The first one that matches decides, before CrowdSec does."
        action={
          <>
            {!serviceId && own.length > 0 && (
              <Segmented
                label="Filter by action"
                options={[...FILTERS]}
                value={filter}
                onChange={setFilter}
              />
            )}
            {serviceId && canEdit && all.length > 1 && (
              <Button
                variant="outline"
                nativeButton={false}
                render={<Link href="/fugu?tab=rules" />}
              >
                Change Order
              </Button>
            )}
            {canEdit && (
              <Button
                type="button"
                className="max-sm:flex-1"
                disabled={!query.data}
                onClick={() => setEditing("new")}
              >
                <PlusIcon />
                Add Rule
              </Button>
            )}
          </>
        }
      />
      <LoadError what="the rules" query={query} />
      {failed && (
        <p role="alert" className="text-xs wrap-anywhere text-destructive">
          {failureMessage(failed.action, failed.error)}
        </p>
      )}
      {query.isPending && (
        <p className="text-xs text-muted-foreground">Loading...</p>
      )}
      {query.data && own.length === 0 && (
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
      {own.length > 0 && rules.length === 0 && (
        <p className="text-xs text-muted-foreground">
          No rule {filter === "deny" ? "denies" : "allows"} requests.
        </p>
      )}
      {rules.length > 0 && (
        <div
          data-slot="panel-table"
          className="-mx-5 -mb-5 overflow-x-auto sm:-mx-6 sm:-mb-6"
        >
          <table className="table-bleed w-full text-left text-xs">
            <thead className="border-b border-border tk-label text-muted-foreground">
              <tr>
                <th className="px-4 py-3">Order</th>
                <th className="px-4 py-3 max-sm:pl-0">Name</th>
                <th className="hidden px-4 py-3 sm:table-cell">Conditions</th>
                <th className="hidden px-4 py-3 md:table-cell">Action</th>
                {!serviceId && (
                  <th className="hidden px-4 py-3 xl:table-cell">Service</th>
                )}
                <th className="hidden px-4 py-3 xl:table-cell">Ends</th>
                {canEdit && (
                  <th className="hidden px-4 py-3 sm:table-cell">
                    <span className="sr-only">Actions</span>
                  </th>
                )}
              </tr>
            </thead>
            <SortableGroup
              as="tbody"
              ids={rules.map((rule) => rule.id)}
              disabled={!canMove || isPartial || busy}
              onChange={(to, from) => {
                save.reset()
                remove.reset()
                return order.mutateAsync({ from, to })
              }}
              className="divide-y divide-border"
            >
              {(id, index) => {
                const rule = rules.find((r) => r.id === id)
                // Someone else deleted it during the move.
                if (!rule) return null
                return (
                  <SortableItem
                    key={id}
                    as="tr"
                    id={id}
                    className="align-top hover:bg-muted/20"
                  >
                    <td className="px-4 py-3">
                      <div className="flex items-center gap-1 text-muted-foreground tabular-nums">
                        {canMove && (
                          <span className="-my-2 -ml-2">
                            <SortableHandle
                              name={rule.name}
                              hint={
                                isPartial
                                  ? "Show all rules to change the order"
                                  : undefined
                              }
                            />
                          </span>
                        )}
                        {isPartial ? ids.indexOf(id) + 1 : index + 1}
                      </div>
                    </td>
                    <td className="px-4 py-3 max-sm:w-full max-sm:pl-0 xl:min-w-52">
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
                      <Action
                        action={rule.action}
                        className="mt-1 flex md:hidden"
                      />
                      <div className="mt-1 sm:hidden">
                        <Conditions rule={rule} />
                      </div>
                      {(!serviceId || rule.until) && (
                        <p className="mt-1 text-muted-foreground xl:hidden">
                          {[
                            !serviceId && serviceName(rule),
                            rule.until && `ends in ${timeLeft(rule)}`,
                          ]
                            .filter(Boolean)
                            .join(", ")}
                        </p>
                      )}
                      {rule.lastMatch && (
                        <p className="mt-1 text-muted-foreground tabular-nums">
                          Matched {rule.matches.toLocaleString("en-US")}{" "}
                          {rule.matches === 1 ? "time" : "times"}, last{" "}
                          {formatRelativeTime(rule.lastMatch).toLowerCase()}
                        </p>
                      )}
                      {rule.idle && (
                        <p className="mt-1 text-amber-700 dark:text-amber-400">
                          Denies nothing: {rule.idle}
                        </p>
                      )}
                      {canEdit && (
                        <div className="mt-1 -ml-2.5 flex items-center gap-1 sm:hidden">
                          <RowActions
                            name={rule.name}
                            actions={actionsOf(rule)}
                          />
                        </div>
                      )}
                    </td>
                    <td className="hidden w-2/5 px-4 py-3 sm:table-cell">
                      <Conditions rule={rule} />
                    </td>
                    <td className="hidden px-4 py-3 whitespace-nowrap md:table-cell">
                      <Action action={rule.action} />
                    </td>
                    {!serviceId && (
                      <td className="hidden min-w-32 px-4 py-3 text-muted-foreground xl:table-cell">
                        {serviceName(rule)}
                      </td>
                    )}
                    <td className="hidden px-4 py-3 whitespace-nowrap text-muted-foreground tabular-nums xl:table-cell">
                      {timeLeft(rule) ? `In ${timeLeft(rule)}` : "Never"}
                    </td>
                    {canEdit && (
                      <td className="hidden px-4 py-3 sm:table-cell">
                        <div className="-my-1.5 flex items-center justify-end">
                          <RowActions
                            name={rule.name}
                            actions={actionsOf(rule)}
                          />
                        </div>
                      </td>
                    )}
                  </SortableItem>
                )
              }}
            </SortableGroup>
          </table>
        </div>
      )}
      {editing && (
        <RuleDialog
          rule={editing === "new" ? undefined : editing}
          hasOthers={all.length > 0}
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

const SHOWN_GROUPS = 3
const SHOWN_LENGTH = 160

/** One line for each group. What is long, such as a list of countries, is cut until asked for. */
function Conditions({ rule: { any } }: { rule: FuguOwnRule }) {
  const [isOpen, setIsOpen] = React.useState(false)
  const lines = any.map((group) => group.map(describeCondition).join(" and "))
  const isLong =
    lines.length > SHOWN_GROUPS || lines.some((l) => l.length > SHOWN_LENGTH)
  const shown =
    isLong && !isOpen
      ? lines
          .slice(0, SHOWN_GROUPS)
          .map((l) =>
            l.length > SHOWN_LENGTH
              ? `${l.slice(0, SHOWN_LENGTH).replace(/,?\s\S{0,30}$/, "")}...`
              : l
          )
      : lines
  return (
    <>
      <ul className="space-y-0.5 wrap-anywhere text-muted-foreground">
        {shown.map((line, i) => (
          // The list is only ever replaced as a whole.
          // oxlint-disable-next-line react/no-array-index-key
          <li key={i}>
            {i > 0 && "or "}
            {line}
          </li>
        ))}
      </ul>
      {isLong && (
        <button
          type="button"
          aria-expanded={isOpen}
          className="py-1 text-foreground underline underline-offset-4 max-sm:min-h-11"
          onClick={() => setIsOpen(!isOpen)}
        >
          {isOpen ? "Show Less" : "Show All"}
        </button>
      )}
    </>
  )
}

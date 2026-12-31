"use client"

import * as React from "react"
import Link from "next/link"
import {
  CaretDownIcon,
  MagnifyingGlassIcon,
  ShieldCheckIcon,
} from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { EmptyState } from "@/components/ui/empty-state"
import { FilterBar } from "@/components/ui/filter-bar"
import { LoadError } from "@/components/ui/load-error"
import { Segmented } from "@/components/ui/segmented"
import { usePlatformData } from "@/context/platform-data-context"
import { useFuguServices, useSetFuguModes } from "@/hooks/use-fugu"
import { formatDateTime, formatRelativeTime } from "@/lib/adapters"
import { confirmAction, type ConfirmOptions } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import { FUGU_MODES } from "@/lib/fugu"
import { isAdminRole } from "@/lib/roles"
import { cn } from "@/lib/utils"
import type { FuguMode, FuguServiceMode } from "@/services/fugu.service"
import type { ProjectService } from "@/types/platform"

type Row = FuguServiceMode & { service: ProjectService; project: string }

type Group = "block" | "pass" | "missing"

const GROUPS: { id: Group; label: string }[] = [
  { id: "block", label: "Blocking" },
  { id: "pass", label: "Monitor or Off" },
  { id: "missing", label: "No Fugu on the node" },
]

const groupOf = ({ installed, mode }: Row): Group =>
  !installed ? "missing" : mode === "block" ? "block" : "pass"

const MAX_NAMES = 10

/** "web, api, and blog", and how many more there are. */
function listNames(rows: Row[]): string {
  const names = rows.slice(0, MAX_NAMES).map(({ service }) => service.name)
  if (rows.length > MAX_NAMES) names.push(`${rows.length - MAX_NAMES} more`)
  return new Intl.ListFormat("en").format(names)
}

/** What to ask before the mode changes. Nobody notices when Monitor begins. */
function question(rows: Row[], to: FuguMode): ConfirmOptions | undefined {
  const asked =
    to === "monitor" ? rows.filter(({ mode }) => mode === "block") : rows
  if (asked.length === 0) return undefined
  const one = asked.length === 1
  const name = one ? asked[0].service.name : `${asked.length} services`
  const which = one ? "" : ` This is for ${listNames(asked)}.`
  if (to === "block")
    return {
      title: `Block attacks on ${name}?`,
      description: `Attacks get a 403 error page, and so does an honest request that looks like one.${which}`,
      label: "Block Attacks",
    }
  if (to === "off")
    return {
      title: `Switch Fugu off for ${name}?`,
      description: `${one ? "Its" : "Their"} requests are no longer checked, and the bans that Fugu began end.${which}`,
      label: "Switch Off",
      destructive: true,
    }
  return {
    title: `Stop blocking on ${name}?`,
    description: `Attacks reach the ${one ? "service" : "services"} and are only listed. The bans that Fugu began end.${which}`,
    label: "Stop Blocking",
    destructive: true,
  }
}

/** The mode of every service that can have web requests, and how often it is attacked. */
export function FuguServicesTab() {
  const { currentUser, services, projects } = usePlatformData()
  const canEdit = isAdminRole(currentUser.role)
  const query = useFuguServices()
  const save = useSetFuguModes()
  const [group, setGroup] = React.useState<Group>()
  const [search, setSearch] = React.useState("")
  const [chosen, setChosen] = React.useState<string[]>([])

  const rows: Row[] = (query.data ?? []).flatMap((row) => {
    const service = services.find(({ id }) => id === row.serviceId)
    if (!service) return []
    const project = projects.find(({ id }) => id === service.projectId)
    return [{ ...row, service, project: project?.name ?? "" }]
  })
  const wanted = search.trim().toLowerCase()
  const shown = rows.filter(
    (row) =>
      (!group || groupOf(row) === group) &&
      [row.service.name, row.project, row.service.targetNodeName].some((text) =>
        text?.toLowerCase().includes(wanted)
      )
  )
  const isFiltered = Boolean(group || wanted)
  // A row that a filter hides is never changed.
  const choosable = shown.filter(({ installed }) => installed)
  const picked = choosable.filter(({ serviceId }) => chosen.includes(serviceId))
  const failed = save.data ?? []

  const change = async (targets: Row[], mode: FuguMode) => {
    const changed = targets.filter((row) => row.mode !== mode)
    if (changed.length > 0) {
      const ask = question(changed, mode)
      if (ask && !(await confirmAction(ask))) return
      save.mutate({ serviceIds: changed.map((row) => row.serviceId), mode })
    }
    if (targets === picked) setChosen([])
  }

  if (!query.data) {
    return query.error ? (
      <LoadError what="the services" query={query} />
    ) : (
      <p className="border border-border bg-card p-5 text-xs text-muted-foreground">
        Loading...
      </p>
    )
  }
  if (rows.length === 0) {
    return (
      <EmptyState
        icon={ShieldCheckIcon}
        title="No services yet"
        description="A service with web requests shows up here."
      />
    )
  }

  return (
    <section aria-label="Services" className="tk-enter min-w-0 space-y-4">
      <LoadError what="the services" query={query} />
      <fieldset
        aria-label="Filter by protection"
        className="grid grid-cols-3 divide-x divide-border border border-border bg-card"
      >
        {GROUPS.map(({ id, label }) => (
          <button
            key={id}
            type="button"
            aria-pressed={group === id}
            onClick={() => setGroup(group === id ? undefined : id)}
            className={cn(
              "flex flex-col gap-0.5 px-3 py-3 text-left transition-colors sm:flex-row sm:items-baseline sm:gap-2 sm:px-6",
              group === id ? "bg-muted" : "hover:bg-muted/40"
            )}
          >
            <span className="text-lg font-semibold text-foreground tabular-nums">
              {rows.filter((row) => groupOf(row) === id).length}
            </span>
            <span className="text-xs text-muted-foreground">{label}</span>
          </button>
        ))}
      </fieldset>

      <FilterBar
        searchLabel="Search by service, project or node"
        search={search}
        onSearch={setSearch}
        result={isFiltered ? `${shown.length} of ${rows.length}` : undefined}
        end={
          picked.length > 0 && (
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <Button
                    type="button"
                    variant="outline"
                    disabled={save.isPending}
                  >
                    Change Mode of {picked.length}
                    <CaretDownIcon />
                  </Button>
                }
              />
              <DropdownMenuContent>
                {FUGU_MODES.map(({ id, label }) => (
                  <DropdownMenuItem
                    key={id}
                    onClick={() => void change(picked, id)}
                  >
                    {label}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
          )
        }
      />

      {failed.length > 0 && (
        <ul role="alert" className="space-y-1 text-xs text-destructive">
          {failed.map(({ serviceId, error }) => (
            <li key={serviceId} className="wrap-anywhere">
              {failureMessage(
                `change the mode of ${services.find(({ id }) => id === serviceId)?.name ?? "a deleted service"}`,
                error
              )}
            </li>
          ))}
        </ul>
      )}

      {shown.length === 0 ? (
        <EmptyState
          icon={MagnifyingGlassIcon}
          title="No matching services"
          description="No service matches the search and the filter."
          actionLabel="Reset Filters"
          onAction={() => {
            setGroup(undefined)
            setSearch("")
          }}
        />
      ) : (
        <div
          data-slot="panel-table"
          className="overflow-x-auto border border-border bg-card"
        >
          <table className="table-bleed w-full text-left text-xs">
            <thead className="border-b border-border tk-label text-muted-foreground">
              <tr>
                {canEdit && (
                  <th className="w-10 py-3">
                    <label className="tk-hit inline-flex align-middle">
                      <Checkbox
                        className="z-10"
                        aria-label="Choose all services"
                        disabled={choosable.length === 0}
                        checked={
                          choosable.length > 0 &&
                          picked.length === choosable.length
                        }
                        onChange={(e) =>
                          setChosen(
                            e.target.checked
                              ? choosable.map(({ serviceId }) => serviceId)
                              : []
                          )
                        }
                      />
                    </label>
                  </th>
                )}
                <th className="px-4 py-3 max-sm:px-2">Service</th>
                <th className="hidden px-4 py-3 xl:table-cell">Project</th>
                <th className="hidden px-4 py-3 lg:table-cell">Node</th>
                <th className="hidden px-4 py-3 text-right sm:table-cell">
                  Attacks in 24h
                </th>
                <th className="hidden px-4 py-3 md:table-cell">Last attack</th>
                <th className="px-4 py-3 max-sm:px-2">Mode</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {shown.map(({ service, project, ...row }) => {
                const isChecked = row.installed && row.mode !== "off"
                // Without a check, 0 would say that nobody attacks it.
                const attacks =
                  isChecked || row.attacks > 0
                    ? row.attacks.toLocaleString("en-US")
                    : undefined
                return (
                  <tr
                    key={row.serviceId}
                    className="transition-colors hover:bg-muted/20"
                  >
                    {canEdit && (
                      <td className="py-3">
                        {row.installed && (
                          <label className="tk-hit inline-flex align-middle">
                            <Checkbox
                              className="z-10"
                              aria-label={`Choose ${service.name}`}
                              checked={chosen.includes(row.serviceId)}
                              onChange={(e) =>
                                setChosen(
                                  e.target.checked
                                    ? [...chosen, row.serviceId]
                                    : chosen.filter(
                                        (id) => id !== row.serviceId
                                      )
                                )
                              }
                            />
                          </label>
                        )}
                      </td>
                    )}
                    <td className="px-4 py-3 max-sm:px-2">
                      <Link
                        href={`/projects/${service.projectId}/services/${service.id}?tab=fugu`}
                        className="font-medium wrap-anywhere text-foreground hover:underline"
                      >
                        {service.name}
                      </Link>
                      {attacks && (
                        <span className="block text-muted-foreground tabular-nums sm:hidden">
                          {attacks} {row.attacks === 1 ? "attack" : "attacks"}{" "}
                          in 24h
                        </span>
                      )}
                    </td>
                    <td className="hidden px-4 py-3 text-muted-foreground xl:table-cell">
                      {project}
                    </td>
                    <td className="hidden px-4 py-3 text-muted-foreground lg:table-cell">
                      {service.targetNodeName}
                    </td>
                    <td className="hidden px-4 py-3 text-right text-foreground tabular-nums sm:table-cell">
                      {attacks ?? <Unknown label="Not checked" />}
                    </td>
                    <td className="hidden px-4 py-3 whitespace-nowrap text-muted-foreground md:table-cell">
                      {row.lastAttack ? (
                        <time
                          dateTime={row.lastAttack}
                          title={formatDateTime(row.lastAttack)}
                        >
                          {formatRelativeTime(row.lastAttack)}
                        </time>
                      ) : (
                        <Unknown label="None listed" />
                      )}
                    </td>
                    <td className="px-4 py-3 max-sm:px-2">
                      {!row.installed ? (
                        <Link
                          href={`/nodes/${service.targetNodeId}?tab=fugu`}
                          className="text-muted-foreground underline underline-offset-4 hover:text-foreground"
                        >
                          Fugu is not on this node
                        </Link>
                      ) : canEdit ? (
                        <Segmented
                          size="sm"
                          label={`Mode of ${service.name}`}
                          options={FUGU_MODES}
                          value={row.mode}
                          disabled={save.isPending}
                          onChange={(next) =>
                            void change([{ service, project, ...row }], next)
                          }
                          className="w-fit"
                        />
                      ) : (
                        FUGU_MODES.find(({ id }) => id === row.mode)?.label
                      )}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}

function Unknown({ label }: { label: string }) {
  return (
    <span title={label} className="text-muted-foreground">
      <span aria-hidden="true">–</span>
      <span className="sr-only">{label}</span>
    </span>
  )
}

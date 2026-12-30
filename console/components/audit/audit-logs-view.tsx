"use client"

import * as React from "react"
import {
  CheckIcon,
  DownloadSimpleIcon,
  EyeIcon,
  HardDrivesIcon,
  MagnifyingGlassIcon,
  ScrollIcon,
  ShieldIcon,
  UserIcon,
} from "@phosphor-icons/react"

import { PageHeader } from "@/components/layout/page-header"
import { Button } from "@/components/ui/button"
import { CodeHighlighter } from "@/components/ui/code-highlighter"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { DetailItem } from "@/components/ui/detail-item"
import { EmptyState } from "@/components/ui/empty-state"
import { FilterBar } from "@/components/ui/filter-bar"
import {
  SearchableSelect,
  type SelectOption,
} from "@/components/ui/searchable-select"
import { auditActionLabel, formatDateTime } from "@/lib/adapters"
import { Pager } from "@/components/ui/pager"
import { LoadError } from "@/components/ui/load-error"
import { usePageNumber } from "@/hooks/use-pages"
import { useAuditLogPage } from "@/hooks/use-audit"
import { failureMessage } from "@/lib/failure"
import { auditLogsToCsv, getAllAuditLogs } from "@/services/audit.service"
import { cn } from "@/lib/utils"
import { AuditLogEntry } from "@/types/platform"

function ActorIcon({ type }: { type: AuditLogEntry["actor"]["type"] }) {
  const Icon =
    type === "user" ? UserIcon : type === "agent" ? HardDrivesIcon : ShieldIcon
  return <Icon className="size-3.5 shrink-0 text-muted-foreground" />
}

export function AuditLogsView() {
  const [searchQuery, setSearchQuery] = React.useState("")
  const [selectedCategory, setSelectedCategory] = React.useState("all")
  const [selectedActorType, setSelectedActorType] = React.useState("all")
  const [selectedStatus, setSelectedStatus] = React.useState("all")
  const [selectedEntry, setSelectedEntry] =
    React.useState<AuditLogEntry | null>(null)
  const [isExporting, setIsExporting] = React.useState(false)
  const [exportNotice, setExportNotice] = React.useState(false)
  const [exportError, setExportError] = React.useState<string | null>(null)

  // The server searches the whole log, so it is asked once the typing stops.
  const [search, setSearch] = React.useState("")
  React.useEffect(() => {
    const timer = setTimeout(() => setSearch(searchQuery.trim()), 300)
    return () => clearTimeout(timer)
  }, [searchQuery])

  const chosen = (value: string) => (value === "all" ? "" : value)
  const filters = {
    search,
    category: chosen(selectedCategory),
    actorType: chosen(selectedActorType),
    status: chosen(selectedStatus),
  }
  const isFiltered = Object.values(filters).some(Boolean)
  const [page, setPage] = usePageNumber(JSON.stringify(filters))
  const query = useAuditLogPage(filters, page)
  const entries = query.data?.items ?? []

  const categoryOptions: SelectOption[] = [
    { value: "all", label: "All categories" },
    {
      value: "deployment",
      label: "Deployment events",
      description: "Builds and deployments",
    },
    {
      value: "node",
      label: "Node & agent events",
      description: "Agent heartbeats and registrations",
    },
    {
      value: "project",
      label: "Projects",
      description: "Project creation and updates",
    },
    {
      value: "security",
      label: "Security & keys",
      description: "Tokens and mutual TLS certificates",
    },
    {
      value: "config",
      label: "Cluster configuration",
      description: "Changes to the settings",
    },
  ]

  const actorTypeOptions: SelectOption[] = [
    { value: "all", label: "All actor types" },
    {
      value: "user",
      label: "Users",
      description: "Actions taken in the console",
    },
    {
      value: "agent",
      label: "Agents",
      description: "Events reported by agents",
    },
    {
      value: "system",
      label: "System",
      description: "Cron jobs and security tasks",
    },
  ]

  const statusOptions: SelectOption[] = [
    { value: "all", label: "All statuses" },
    {
      value: "success",
      label: "Success",
      description: "The action completed",
    },
    {
      value: "failure",
      label: "Failed",
      description: "Rejected or encountered errors",
    },
  ]

  const resetFilters = () => {
    setSelectedCategory("all")
    setSelectedActorType("all")
    setSelectedStatus("all")
    setSearchQuery("")
  }

  const handleExportCsv = async () => {
    setIsExporting(true)
    setExportError(null)
    try {
      const csv = auditLogsToCsv(await getAllAuditLogs(filters))
      const url = URL.createObjectURL(
        new Blob([csv], { type: "text/csv;charset=utf-8;" })
      )
      const link = document.createElement("a")
      link.href = url
      link.download = `tako-audit-trail-${new Date().toISOString().slice(0, 10)}.csv`
      document.body.appendChild(link)
      link.click()
      document.body.removeChild(link)
      URL.revokeObjectURL(url)
      setExportNotice(true)
      setTimeout(() => setExportNotice(false), 3000)
    } catch (error) {
      setExportError(failureMessage("export the audit log", error))
    } finally {
      setIsExporting(false)
    }
  }

  if (query.isPending && !isFiltered) {
    return (
      <div className="space-y-6">
        <PageHeader
          title="Audit log"
          description="Deployments, agent connections and security events."
        />
        <div className="tk-enter flex h-64 items-center justify-center border border-border bg-card">
          <div className="flex items-center gap-2 font-mono text-xs text-muted-foreground">
            <span className="size-2 animate-pulse bg-emerald-500" />
            Loading the audit log...
          </div>
        </div>
      </div>
    )
  }

  if (
    entries.length === 0 &&
    page === 1 &&
    !isFiltered &&
    !query.isPlaceholderData
  ) {
    return (
      <div className="space-y-6">
        <PageHeader
          title="Audit log"
          description="Deployments, agent connections and security events."
        />

        <EmptyState
          icon={ScrollIcon}
          title="No events recorded"
          description="Deployments, node connections and security changes appear here."
        />
      </div>
    )
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title="Audit log"
        description="Deployments, node registrations and security changes."
        primary={{
          label: isExporting
            ? "Exporting..."
            : exportNotice
              ? "CSV exported"
              : "Export CSV",
          icon: exportNotice ? CheckIcon : DownloadSimpleIcon,
          iconClassName: exportNotice ? "text-emerald-500" : undefined,
          variant: "outline",
          onClick: handleExportCsv,
          disabled: isExporting || entries.length === 0,
        }}
      />

      {exportError && (
        <p role="alert" className="text-xs text-destructive">
          {exportError}
        </p>
      )}

      <FilterBar
        searchLabel="Search the audit log"
        search={searchQuery}
        onSearch={setSearchQuery}
        activeCount={
          [selectedCategory, selectedActorType, selectedStatus].filter(
            (value) => value !== "all"
          ).length
        }
        end={
          (isFiltered || searchQuery.trim()) && (
            <Button
              type="button"
              variant="ghost"
              onClick={resetFilters}
              className="max-md:hidden"
            >
              Reset
            </Button>
          )
        }
      >
        <SearchableSelect
          aria-label="Filter by category"
          value={selectedCategory}
          onChange={setSelectedCategory}
          options={categoryOptions}
          className="w-40"
        />
        <SearchableSelect
          aria-label="Filter by actor"
          value={selectedActorType}
          onChange={setSelectedActorType}
          options={actorTypeOptions}
          className="w-40"
        />
        <SearchableSelect
          aria-label="Filter by status"
          value={selectedStatus}
          onChange={setSelectedStatus}
          options={statusOptions}
          className="w-32"
        />
      </FilterBar>

      {/* Audit Log Table */}
      {query.error && !query.data ? (
        <LoadError what="the audit log" query={query} />
      ) : query.isPending ? null : entries.length === 0 ? (
        <EmptyState
          icon={MagnifyingGlassIcon}
          title="No matching audit records"
          description="No audit records matched your current query and filter criteria."
          actionLabel="Clear filters"
          onAction={resetFilters}
        />
      ) : (
        <div className="tk-enter overflow-x-auto border border-border bg-card">
          <table className="w-full text-left text-xs">
            <thead className="border-b border-border tk-label text-muted-foreground">
              <tr>
                <th className="px-4 py-3">Event</th>
                <th className="hidden px-4 py-3 sm:table-cell">Target</th>
                <th className="hidden px-4 py-3 md:table-cell">Actor</th>
                <th className="hidden px-4 py-3 lg:table-cell">Details</th>
                <th className="px-4 py-3 text-right">Time</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {entries.map((entry) => {
                const isSuccess = entry.status === "success"
                return (
                  <tr
                    key={entry.id}
                    className="transition-colors hover:bg-muted/30"
                  >
                    {/* Event & Status */}
                    <td
                      className="px-4 py-3 max-sm:w-full max-sm:max-w-0"
                      aria-label={`Event: ${auditActionLabel(entry.action)}`}
                    >
                      <div className="min-w-0">
                        <button
                          type="button"
                          onClick={() => setSelectedEntry(entry)}
                          className="block max-w-full truncate text-left text-sm font-medium text-foreground hover:underline"
                        >
                          {auditActionLabel(entry.action)}
                        </button>
                        <span className="text-muted-foreground capitalize">
                          {entry.category}
                        </span>
                        {!isSuccess && (
                          <span className="text-destructive">, failed</span>
                        )}
                        <span className="block truncate font-mono text-muted-foreground sm:hidden">
                          {entry.target}
                        </span>
                      </div>
                    </td>

                    {/* Target Resource */}
                    <td className="hidden px-4 py-3 font-mono text-xs sm:table-cell">
                      <span
                        className="block max-w-[200px] truncate text-foreground"
                        title={entry.target}
                      >
                        {entry.target}
                      </span>
                    </td>

                    {/* Actor */}
                    <td className="hidden px-4 py-3 md:table-cell">
                      <div className="flex items-center gap-1.5 text-muted-foreground">
                        <ActorIcon type={entry.actor.type} />
                        <span
                          className="max-w-[160px] truncate text-foreground"
                          title={entry.actor.name}
                        >
                          {entry.actor.name}
                        </span>
                      </div>
                    </td>

                    {/* Summary Details */}
                    <td className="hidden w-1/2 max-w-0 px-4 py-3 text-muted-foreground lg:table-cell">
                      <span
                        className="block truncate text-xs"
                        title={entry.details}
                      >
                        {entry.details}
                      </span>
                    </td>

                    {/* Timestamp & Action */}
                    <td
                      className="px-4 py-3 text-right"
                      aria-label={`Timestamp: ${entry.timestamp}`}
                    >
                      <div className="flex items-center justify-end gap-2 text-muted-foreground tabular-nums">
                        <span
                          className="whitespace-nowrap"
                          title={entry.timestamp}
                        >
                          {formatDateTime(entry.timestamp)}
                        </span>
                        <Button
                          size="icon-sm"
                          variant="ghost"
                          onClick={() => setSelectedEntry(entry)}
                          className="shrink-0 text-muted-foreground hover:text-foreground max-sm:hidden"
                          title="Inspect audit record"
                          aria-label={`Inspect audit record: ${auditActionLabel(entry.action)}`}
                        >
                          <EyeIcon />
                        </Button>
                      </div>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}

      <Pager
        page={page}
        isLoading={query.isPlaceholderData}
        onNewer={page > 1 ? () => setPage(page - 1) : undefined}
        onOlder={query.data?.hasOlder ? () => setPage(page + 1) : undefined}
      />

      {/* Inspect Audit Entry Dialog */}
      <Dialog
        open={selectedEntry !== null}
        onOpenChange={(open) => !open && setSelectedEntry(null)}
      >
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ScrollIcon className="size-4 shrink-0 text-primary" />
              <span className="min-w-0 break-words">
                {auditActionLabel(selectedEntry?.action ?? "")}
              </span>
            </DialogTitle>
          </DialogHeader>

          {selectedEntry && (
            <div className="min-w-0 space-y-4 text-sm">
              {selectedEntry.details && (
                <p className="wrap-anywhere text-foreground">
                  {selectedEntry.details}
                </p>
              )}

              <dl className="space-y-3 sm:space-y-2">
                <DetailItem label="Result">
                  <span
                    className={cn(
                      selectedEntry.status !== "success" && "text-destructive"
                    )}
                  >
                    {selectedEntry.status === "success"
                      ? "Succeeded"
                      : "Failed"}
                  </span>
                </DetailItem>
                <DetailItem label="By">
                  <span className="inline-flex max-w-full items-center gap-1.5">
                    <ActorIcon type={selectedEntry.actor.type} />
                    <span className="wrap-anywhere">
                      {selectedEntry.actor.name}
                    </span>
                  </span>
                </DetailItem>
                <DetailItem label="Target">
                  <span className="font-mono text-xs wrap-anywhere">
                    {selectedEntry.target}
                  </span>
                </DetailItem>
                <DetailItem label="Category">
                  <span className="capitalize">{selectedEntry.category}</span>
                </DetailItem>
                <DetailItem label="Time">
                  <span title={selectedEntry.timestamp}>
                    {formatDateTime(selectedEntry.timestamp)}
                  </span>
                </DetailItem>
              </dl>

              <section className="space-y-2">
                <h3 className="font-medium text-foreground">Event details</h3>
                <CodeHighlighter
                  language="json"
                  code={JSON.stringify({ ...selectedEntry }, null, 2)}
                  maxHeight="max-h-64"
                  showCopy={true}
                  showLineNumbers={true}
                />
              </section>
            </div>
          )}
        </DialogContent>
      </Dialog>
    </div>
  )
}

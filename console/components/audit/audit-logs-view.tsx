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
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { EmptyState } from "@/components/ui/empty-state"
import { Input } from "@/components/ui/input"
import {
  SearchableSelect,
  type SelectOption,
} from "@/components/ui/searchable-select"
import { formatDateTime } from "@/lib/adapters"
import { LoadError } from "@/components/ui/load-error"
import { useAuditLogPages } from "@/hooks/use-audit"
import { failureMessage } from "@/lib/failure"
import { auditLogsToCsv, getAllAuditLogs } from "@/services/audit.service"
import { cn } from "@/lib/utils"
import { AuditLogEntry } from "@/types/platform"

// The line of the search field beside the filters.
const FILTER_BORDER =
  "border-border aria-expanded:border-ring dark:border-border dark:aria-expanded:border-ring"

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
  const query = useAuditLogPages(filters)
  const entries = query.data ?? []

  const categoryOptions: SelectOption[] = [
    { value: "all", label: "All Categories" },
    {
      value: "deployment",
      label: "Deployment Events",
      description: "Builds and deployments",
    },
    {
      value: "node",
      label: "Node & Agent Events",
      description: "Agent heartbeats and registrations",
    },
    {
      value: "project",
      label: "Projects",
      description: "Project creation and updates",
    },
    {
      value: "security",
      label: "Security & Keys",
      description: "Tokens and mutual TLS certificates",
    },
    {
      value: "config",
      label: "Cluster Configuration",
      description: "Changes to the settings",
    },
  ]

  const actorTypeOptions: SelectOption[] = [
    { value: "all", label: "All Actor Types" },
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
    { value: "all", label: "All Statuses" },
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

  if (query.data?.length === 0 && !isFiltered && !query.isPlaceholderData) {
    return (
      <div className="space-y-6">
        <PageHeader
          title="Audit log"
          description="Deployments, agent connections and security events."
        />

        <EmptyState
          icon={ScrollIcon}
          title="No Audit Logs Recorded"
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
              ? "CSV Exported"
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

      {/* Filter Toolbar */}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {/* Search */}
        <div className="relative">
          <MagnifyingGlassIcon className="absolute top-2.5 left-2.5 size-4 text-muted-foreground" />
          <Input
            placeholder="Search..."
            aria-label="Search the audit log"
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            className="border-border pl-9"
          />
        </div>

        {/* Category */}
        <SearchableSelect
          value={selectedCategory}
          onChange={(val) => setSelectedCategory(val)}
          options={categoryOptions}
          placeholder="Filter category..."
          triggerClassName={FILTER_BORDER}
        />

        {/* Actor Type */}
        <SearchableSelect
          value={selectedActorType}
          onChange={(val) => setSelectedActorType(val)}
          options={actorTypeOptions}
          placeholder="Filter actor..."
          triggerClassName={FILTER_BORDER}
        />

        {/* Status */}
        <SearchableSelect
          value={selectedStatus}
          onChange={(val) => setSelectedStatus(val)}
          options={statusOptions}
          placeholder="Filter status..."
          triggerClassName={FILTER_BORDER}
        />
      </div>

      {/* Filter result count */}
      <div className="flex items-center justify-between text-xs text-muted-foreground">
        <span className="font-mono">
          {query.hasNextPage ? "Latest" : "All"} {entries.length}{" "}
          {isFiltered ? "matching entries" : "entries"}
        </span>
        {(selectedCategory !== "all" ||
          selectedActorType !== "all" ||
          selectedStatus !== "all" ||
          searchQuery.trim()) && (
          <Button
            type="button"
            size="xs"
            variant="ghost"
            onClick={() => {
              setSelectedCategory("all")
              setSelectedActorType("all")
              setSelectedStatus("all")
              setSearchQuery("")
            }}
            className="text-xs text-primary hover:underline"
          >
            Reset Filters
          </Button>
        )}
      </div>

      {/* Audit Log Table */}
      {query.error && !query.data ? (
        <LoadError what="the audit log" query={query} />
      ) : query.isPending ? null : entries.length === 0 ? (
        <EmptyState
          icon={MagnifyingGlassIcon}
          title="No Matching Audit Records"
          description="No audit records matched your current query and filter criteria."
          actionLabel="Clear Filters"
          onAction={() => {
            setSelectedCategory("all")
            setSelectedActorType("all")
            setSelectedStatus("all")
            setSearchQuery("")
          }}
        />
      ) : (
        <div className="tk-enter overflow-x-auto border border-border bg-card">
          <table className="w-full text-left text-xs">
            <thead className="border-b border-border tk-label text-muted-foreground">
              <tr>
                <th className="px-4 py-3">Event</th>
                <th className="px-4 py-3">Target</th>
                <th className="px-4 py-3">Actor</th>
                <th className="hidden px-4 py-3 md:table-cell">Details</th>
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
                      className="px-4 py-3"
                      aria-label={`Event: ${entry.action}`}
                    >
                      <div className="min-w-0">
                        <button
                          type="button"
                          onClick={() => setSelectedEntry(entry)}
                          className="block text-left text-sm font-medium text-foreground hover:underline"
                        >
                          {entry.action}
                        </button>
                        <span className="text-muted-foreground capitalize">
                          {entry.category}
                        </span>
                        {!isSuccess && (
                          <span className="text-destructive">, failed</span>
                        )}
                      </div>
                    </td>

                    {/* Target Resource */}
                    <td className="px-4 py-3 font-mono text-xs">
                      <span
                        className="block max-w-[200px] truncate text-foreground"
                        title={entry.target}
                      >
                        {entry.target}
                      </span>
                    </td>

                    {/* Actor */}
                    <td className="px-4 py-3">
                      <div className="flex items-center gap-1.5 text-muted-foreground">
                        {entry.actor.type === "user" ? (
                          <UserIcon className="size-3.5 shrink-0" />
                        ) : entry.actor.type === "agent" ? (
                          <HardDrivesIcon className="size-3.5 shrink-0" />
                        ) : (
                          <ShieldIcon className="size-3.5 shrink-0" />
                        )}
                        <span
                          className="max-w-[160px] truncate text-foreground"
                          title={entry.actor.name}
                        >
                          {entry.actor.name}
                        </span>
                      </div>
                    </td>

                    {/* Summary Details */}
                    <td className="hidden px-4 py-3 text-muted-foreground md:table-cell">
                      <span
                        className="block max-w-sm truncate text-xs"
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
                          size="icon-xs"
                          variant="ghost"
                          onClick={() => setSelectedEntry(entry)}
                          className="size-7 shrink-0 text-muted-foreground hover:text-foreground"
                          title="Inspect audit record"
                          aria-label={`Inspect audit record: ${entry.action}`}
                        >
                          <EyeIcon className="size-3.5" />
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

      {query.hasNextPage && (
        <div className="flex justify-center">
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={query.isFetchingNextPage}
            onClick={() => void query.fetchNextPage()}
          >
            {query.isFetchingNextPage ? "Loading..." : "Show older entries"}
          </Button>
        </div>
      )}

      {/* Inspect Audit Entry Dialog */}
      <Dialog
        open={selectedEntry !== null}
        onOpenChange={(open) => !open && setSelectedEntry(null)}
      >
        <DialogContent className="flex max-h-[85vh] max-w-4xl flex-col gap-0 overflow-hidden p-0 sm:max-w-4xl">
          <DialogHeader className="shrink-0 border-b border-border p-5 pr-12 pb-4">
            <DialogTitle className="flex items-center gap-2">
              <ScrollIcon className="size-4 shrink-0 text-primary" />
              <span className="truncate">
                Audit Record: {selectedEntry?.action}
              </span>
            </DialogTitle>
            <DialogDescription className="font-mono text-xs">
              Event ID: {selectedEntry?.id} • Timestamp:{" "}
              {selectedEntry?.timestamp}
            </DialogDescription>
          </DialogHeader>

          {selectedEntry && (
            <div className="flex-1 space-y-4 overflow-y-auto p-5 text-xs">
              <div className="grid grid-cols-2 gap-3 border-t border-border pt-3 font-mono">
                <div>
                  <span className="text-muted-foreground">Category:</span>
                  <div className="tk-label text-foreground">
                    {selectedEntry.category}
                  </div>
                </div>

                <div>
                  <span className="text-muted-foreground">Status:</span>
                  <div
                    className={cn(
                      "tk-label",
                      selectedEntry.status === "success"
                        ? "text-emerald-500"
                        : "text-destructive"
                    )}
                  >
                    {selectedEntry.status}
                  </div>
                </div>

                <div>
                  <span className="text-muted-foreground">Actor:</span>
                  <div className="text-foreground">
                    {selectedEntry.actor.name} ({selectedEntry.actor.type})
                  </div>
                </div>

                <div>
                  <span className="text-muted-foreground">
                    Target Resource:
                  </span>
                  <div className="text-foreground">{selectedEntry.target}</div>
                </div>
              </div>

              <div>
                <span className="font-mono text-xs font-semibold text-foreground">
                  Event Description & Payload
                </span>
                <p className="mt-1 border-t border-border pt-3 text-xs leading-relaxed text-foreground">
                  {selectedEntry.details}
                </p>
              </div>

              <div>
                <div className="mb-2 flex items-center justify-between">
                  <span className="tk-label text-muted-foreground">
                    Event details
                  </span>
                </div>

                <CodeHighlighter
                  language="json"
                  code={JSON.stringify({ ...selectedEntry }, null, 2)}
                  maxHeight="max-h-64"
                  showCopy={true}
                  showLineNumbers={true}
                />
              </div>
            </div>
          )}

          <DialogFooter className="shrink-0 border-t border-border bg-muted/10 p-4">
            <DialogClose
              render={
                <Button size="sm" variant="outline">
                  Close
                </Button>
              }
            />
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

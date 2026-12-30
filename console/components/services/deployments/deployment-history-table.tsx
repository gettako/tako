"use client"

import * as React from "react"
import {
  ArrowCounterClockwiseIcon,
  CircleNotchIcon,
  MagnifyingGlassIcon,
  ProhibitIcon,
  ArrowsClockwiseIcon,
} from "@phosphor-icons/react"

import { CountBadge } from "@/components/ui/count-badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { ShowOlder } from "@/components/ui/pager"
import { SearchableSelect } from "@/components/ui/searchable-select"
import {
  DeploymentDot,
  DeploymentStatusText,
} from "@/components/deployments/deployment-status"
import {
  canCancelDeployment,
  canRollbackDeployment,
  DEPLOYMENT_STATUS_FILTER_OPTIONS,
  getDeploymentStatusMeta,
} from "@/lib/status"
import {
  DEPLOYMENT_STATUS,
  type DeploymentRecord,
  type DeploymentStatus,
} from "@/types/platform"
import { formatCommitHash } from "@/lib/adapters"
import { cn } from "@/lib/utils"

const STATUS_OPTIONS = DEPLOYMENT_STATUS_FILTER_OPTIONS.map((option) =>
  option.value === "all" ? { ...option, label: "All statuses" } : option
)

export interface DeploymentHistoryTableProps {
  deployments: DeploymentRecord[]
  selectedDeploymentId?: string
  onSelectDeployment: (deployment: DeploymentRecord) => void
  onRequestRollback: (deployment: DeploymentRecord) => void
  onCancelDeployment?: (deployment: DeploymentRecord) => void
  cancellingId?: string | null
  isDeploying?: boolean
  activeCommitHash?: string
  activeDeploymentId?: string
  isLoading?: boolean
  onRefresh?: () => void
  hasOlder?: boolean
  isLoadingOlder?: boolean
  onShowOlder?: () => void
}

export function DeploymentHistoryTable({
  deployments,
  selectedDeploymentId,
  onSelectDeployment,
  onRequestRollback,
  onCancelDeployment,
  cancellingId = null,
  isDeploying = false,
  activeCommitHash,
  activeDeploymentId,
  isLoading = false,
  onRefresh,
  hasOlder = false,
  isLoadingOlder = false,
  onShowOlder,
}: DeploymentHistoryTableProps) {
  const [searchQuery, setSearchQuery] = React.useState("")
  const [statusFilter, setStatusFilter] = React.useState<
    "all" | DeploymentStatus
  >("all")

  const filteredDeployments = React.useMemo(() => {
    const q = searchQuery.trim().toLowerCase()
    return deployments.filter((dep) => {
      if (statusFilter !== "all" && dep.status !== statusFilter) {
        return false
      }
      if (!q) return true
      const statusMeta = getDeploymentStatusMeta(dep.status)
      const hashMatch = dep.commitHash.toLowerCase().includes(q)
      const msgMatch = dep.message.toLowerCase().includes(q)
      const triggerMatch = dep.triggerBy.toLowerCase().includes(q)
      const statusMatch =
        dep.status.toLowerCase().includes(q) ||
        statusMeta.label.toLowerCase().includes(q)
      const branchMatch = dep.branch
        ? dep.branch.toLowerCase().includes(q)
        : false
      return hashMatch || msgMatch || triggerMatch || statusMatch || branchMatch
    })
  }, [deployments, searchQuery, statusFilter])

  return (
    <div className="tk-enter overflow-hidden border border-border bg-card">
      <div className="flex flex-col gap-3 border-b border-border px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
        <h3 className="text-sm font-medium text-foreground">
          {hasOlder ? "Latest deployments" : "All deployments"}{" "}
          <CountBadge className="ml-1">
            {filteredDeployments.length === deployments.length
              ? deployments.length
              : `${filteredDeployments.length} of ${deployments.length}`}
          </CountBadge>
        </h3>

        <div className="flex items-center gap-2">
          <div className="relative flex min-w-0 flex-1 items-center sm:w-56 sm:flex-none">
            <MagnifyingGlassIcon className="pointer-events-none absolute left-2.5 size-3.5 text-muted-foreground" />
            <Input
              type="search"
              placeholder="Search..."
              aria-label="Search deployments"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              className="border-border pl-8"
            />
          </div>
          <SearchableSelect
            aria-label="Filter deployments by status"
            value={statusFilter}
            onChange={(value) =>
              setStatusFilter(value as "all" | DeploymentStatus)
            }
            options={STATUS_OPTIONS}
            align="end"
            quiet
            className="w-32 shrink-0 sm:w-36"
          />
          {onRefresh && (
            <Button
              type="button"
              variant="outline"
              size="icon"
              onClick={onRefresh}
              disabled={isLoading}
              title="Refresh deployments"
              aria-label="Refresh deployments"
            >
              <ArrowsClockwiseIcon
                className={cn(isLoading && "animate-spin")}
              />
            </Button>
          )}
        </div>
      </div>

      {/* Table Structure */}
      <div className="overflow-x-auto">
        <table className="w-full text-left text-xs">
          <thead className="border-b border-border tk-label text-muted-foreground">
            <tr>
              <th className="w-full px-4 py-3">Deployment</th>
              <th className="hidden px-4 py-3 md:table-cell">Commit</th>
              <th className="hidden px-4 py-3 lg:table-cell">By</th>
              <th className="hidden px-4 py-3 sm:table-cell">Started</th>
              <th className="hidden px-4 py-3 md:table-cell">Duration</th>
              <th className="px-4 py-3">
                <span className="sr-only">Actions</span>
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border">
            {filteredDeployments.length === 0 ? (
              <tr>
                <td
                  colSpan={6}
                  className="py-10 text-center text-xs text-muted-foreground"
                >
                  <p>
                    {searchQuery
                      ? `No deployments matching "${searchQuery}"`
                      : "No deployments match the selected status filter"}
                  </p>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => {
                      setSearchQuery("")
                      setStatusFilter("all")
                    }}
                    className="mt-2 text-primary"
                  >
                    Clear filters
                  </Button>
                </td>
              </tr>
            ) : (
              filteredDeployments.map((dep, index) => {
                const isSelected = selectedDeploymentId === dep.id
                const isLiveStatus = dep.status === DEPLOYMENT_STATUS.SUCCESS
                const isCurrentActive =
                  isLiveStatus &&
                  (activeDeploymentId
                    ? dep.id === activeDeploymentId
                    : dep.commitHash === activeCommitHash) &&
                  !isDeploying
                const isRunning =
                  dep.status === DEPLOYMENT_STATUS.BUILDING ||
                  (isDeploying && index === 0)
                const status = isRunning
                  ? DEPLOYMENT_STATUS.BUILDING
                  : dep.status
                const rollbackAllowed = canRollbackDeployment(dep, {
                  activeDeploymentId: isCurrentActive
                    ? dep.id
                    : activeDeploymentId,
                  isDeploying,
                })

                return (
                  <tr
                    key={dep.id || index}
                    className={cn(
                      "relative transition-colors",
                      isSelected ? "bg-muted" : "hover:bg-muted/30"
                    )}
                  >
                    <td className="w-full max-w-0 px-4 py-3">
                      {isSelected && (
                        <span
                          className="absolute inset-y-0 left-0 w-0.5 bg-foreground"
                          aria-hidden="true"
                        />
                      )}
                      <div className="flex items-center gap-3">
                        <DeploymentDot status={status} />
                        <div className="min-w-0 flex-1">
                          {/* The button covers the row, so a click anywhere selects it. */}
                          <button
                            type="button"
                            onClick={() => onSelectDeployment(dep)}
                            className="block max-w-full truncate text-left text-sm font-medium text-foreground after:absolute after:inset-0"
                            aria-label={`Inspect deployment commit ${dep.commitHash}: ${dep.message}`}
                          >
                            {dep.message}
                          </button>
                          <div className="mt-0.5 flex gap-x-3 overflow-hidden whitespace-nowrap text-muted-foreground">
                            <DeploymentStatusText status={status} />
                            {dep.isRollback && <span>Rollback</span>}
                            <span className="font-mono md:hidden">
                              {formatCommitHash(dep.commitHash)}
                            </span>
                            <span className="ml-auto sm:hidden">
                              {dep.startedAt}
                            </span>
                          </div>
                        </div>
                      </div>
                    </td>
                    <td className="hidden px-4 py-3 whitespace-nowrap md:table-cell">
                      <span className="block font-mono text-foreground">
                        {formatCommitHash(dep.commitHash)}
                      </span>
                      <span
                        className="mt-0.5 block max-w-40 truncate text-muted-foreground"
                        title={dep.branch || "main"}
                      >
                        {dep.branch || "main"}
                      </span>
                    </td>
                    <td className="hidden max-w-40 truncate px-4 py-3 text-muted-foreground lg:table-cell">
                      {dep.triggerBy}
                    </td>
                    <td className="hidden px-4 py-3 whitespace-nowrap text-muted-foreground sm:table-cell">
                      {dep.startedAt}
                    </td>
                    <td className="hidden px-4 py-3 whitespace-nowrap text-muted-foreground tabular-nums md:table-cell">
                      {dep.duration}
                    </td>

                    {/* Actions */}
                    <td className="py-2 pr-4 text-right empty:p-0">
                      <div className="relative z-10 inline-flex">
                        {canCancelDeployment(dep) && onCancelDeployment ? (
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon-sm"
                            title={
                              dep.rawStatus === "queued"
                                ? "Cancel queue"
                                : "Cancel"
                            }
                            aria-label={
                              dep.rawStatus === "queued"
                                ? "Cancel queue"
                                : "Cancel"
                            }
                            disabled={cancellingId === dep.id}
                            onClick={() => onCancelDeployment(dep)}
                            className="text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                          >
                            {cancellingId === dep.id ? (
                              <CircleNotchIcon className="animate-spin" />
                            ) : (
                              <ProhibitIcon />
                            )}
                          </Button>
                        ) : isCurrentActive ? null : (
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon-sm"
                            className="text-muted-foreground"
                            aria-label="Rollback"
                            disabled={!rollbackAllowed}
                            title={
                              rollbackAllowed
                                ? `Rollback to commit ${dep.commitHash.slice(0, 7)}`
                                : isDeploying
                                  ? "Wait for the active deployment to finish before rolling back"
                                  : `Cannot rollback to a ${getDeploymentStatusMeta(status).label.toLowerCase()} deployment`
                            }
                            onClick={() => onRequestRollback(dep)}
                          >
                            <ArrowCounterClockwiseIcon />
                          </Button>
                        )}
                      </div>
                    </td>
                  </tr>
                )
              })
            )}
          </tbody>
        </table>
      </div>

      {hasOlder && onShowOlder && (
        <ShowOlder isLoading={isLoadingOlder} onClick={onShowOlder} />
      )}
    </div>
  )
}

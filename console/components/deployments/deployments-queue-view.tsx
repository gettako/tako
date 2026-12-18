"use client"

import * as React from "react"
import Link from "next/link"
import type { Route } from "next"
import {
  AlertTriangle,
  Ban,
  Clock,
  GitBranch,
  GitCommit,
  Layers,
  Loader2,
  RefreshCw,
  Rocket,
  Search,
  Server,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  useCancelDeploy,
  useDeploymentQueue,
  useRecentDeployments,
} from "@/hooks/use-deployments"
import { formatCommitHash } from "@/lib/adapters"
import {
  canCancelDeployment,
  DEPLOYMENT_STATUS_FILTER_OPTIONS,
  formatCancelDeploymentError,
  getDeploymentStatusMeta,
} from "@/lib/status"
import { cn } from "@/lib/utils"
import {
  DEPLOYMENT_STATUS,
  type DeploymentRecord,
  type DeploymentStatus,
} from "@/types/platform"

export function DeploymentsQueueView() {
  const [statusFilter, setStatusFilter] = React.useState<
    "all" | DeploymentStatus
  >("all")
  const [searchQuery, setSearchQuery] = React.useState("")
  const [cancellingId, setCancellingId] = React.useState<string | null>(null)
  const [isCancellingAllQueued, setIsCancellingAllQueued] =
    React.useState(false)
  const [actionError, setActionError] = React.useState<string | null>(null)

  const {
    data: queue = [],
    isLoading: isLoadingQueue,
    refetch: refetchQueue,
  } = useDeploymentQueue()
  const {
    data: recent = [],
    isLoading: isLoadingRecent,
    refetch: refetchRecent,
  } = useRecentDeployments({ limit: 50 })

  const cancelMutation = useCancelDeploy()

  const activeBuilding = React.useMemo(
    () => queue.filter((d) => d.rawStatus !== "queued"),
    [queue]
  )
  const queuedItems = React.useMemo(
    () => queue.filter((d) => d.rawStatus === "queued"),
    [queue]
  )

  const filteredRecent = React.useMemo(() => {
    const q = searchQuery.trim().toLowerCase()
    return recent.filter((dep) => {
      if (statusFilter !== "all" && dep.status !== statusFilter) return false
      if (!q) return true
      const statusMeta = getDeploymentStatusMeta(dep.status)
      return [
        dep.serviceName,
        dep.serviceSlug,
        dep.projectName,
        dep.nodeName,
        dep.commitHash,
        dep.message,
        dep.branch,
        dep.triggerBy,
        statusMeta.label,
      ]
        .filter(Boolean)
        .some((field) => String(field).toLowerCase().includes(q))
    })
  }, [recent, searchQuery, statusFilter])

  const handleRefresh = async () => {
    await Promise.all([refetchQueue(), refetchRecent()])
  }

  const handleCancelOne = async (dep: DeploymentRecord) => {
    if (!dep.id || cancellingId) return
    setActionError(null)
    setCancellingId(dep.id)
    try {
      await cancelMutation.mutateAsync(dep.id)
      await handleRefresh()
    } catch (err) {
      setActionError(formatCancelDeploymentError(err))
    } finally {
      setCancellingId(null)
    }
  }

  const handleCancelAllQueued = async () => {
    if (queuedItems.length === 0 || isCancellingAllQueued) return
    setActionError(null)
    setIsCancellingAllQueued(true)
    const failures: string[] = []
    try {
      for (const item of queuedItems) {
        try {
          await cancelMutation.mutateAsync(item.id)
        } catch (err) {
          failures.push(formatCancelDeploymentError(err))
        }
      }
      await handleRefresh()
      if (failures.length > 0) {
        setActionError(failures[0])
      }
    } finally {
      setIsCancellingAllQueued(false)
    }
  }

  const serviceHref = (dep: DeploymentRecord): Route =>
    (dep.projectId && dep.serviceId
      ? `/projects/${dep.projectId}/services/${dep.serviceId}`
      : "/projects") as Route

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h1 className="flex items-center gap-2 text-xl font-bold tracking-tight text-foreground">
            <Rocket className="size-5 text-primary" />
            <span>Deployments</span>
          </h1>
          <p className="mt-1 text-xs text-muted-foreground">
            Monitor active builds, manage the cluster deployment queue, and
            inspect recent release history across all services.
          </p>
        </div>

        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={handleRefresh}
          disabled={isLoadingQueue || isLoadingRecent}
          className="gap-1.5 self-start text-xs sm:self-auto"
        >
          <RefreshCw
            className={cn(
              "size-3.5",
              (isLoadingQueue || isLoadingRecent) && "animate-spin text-primary"
            )}
          />
          <span>Refresh</span>
        </Button>
      </div>

      {/* Summary Stats */}
      <div className="grid grid-cols-3 gap-2 sm:gap-4">
        <div className="rounded-lg border border-border bg-card p-3 shadow-xs sm:p-4">
          <div className="flex items-center justify-between font-mono text-xs text-muted-foreground">
            <span>Active Builds</span>
            <Loader2
              className={cn(
                "hidden size-4 text-primary sm:block",
                activeBuilding.length > 0 && "animate-spin"
              )}
            />
          </div>
          <div className="mt-2 font-mono text-2xl font-bold text-foreground">
            {activeBuilding.length}
          </div>
          <p className="mt-1 hidden text-[11px] sm:block text-muted-foreground">
            Currently building or deploying on cluster nodes
          </p>
        </div>

        <div className="rounded-lg border border-border bg-card p-3 shadow-xs sm:p-4">
          <div className="flex items-center justify-between font-mono text-xs text-muted-foreground">
            <span>Queued</span>
            <Clock className="hidden size-4 text-amber-500 sm:block" />
          </div>
          <div className="mt-2 font-mono text-2xl font-bold text-foreground">
            {queuedItems.length}
          </div>
          <p className="mt-1 hidden text-[11px] sm:block text-muted-foreground">
            Waiting for a build slot on target nodes
          </p>
        </div>

        <div className="rounded-lg border border-border bg-card p-3 shadow-xs sm:p-4">
          <div className="flex items-center justify-between font-mono text-xs text-muted-foreground">
            <span>Recent Releases</span>
            <Layers className="hidden size-4 text-emerald-500 sm:block" />
          </div>
          <div className="mt-2 font-mono text-2xl font-bold text-foreground">
            {recent.length}
          </div>
          <p className="mt-1 hidden text-[11px] sm:block text-muted-foreground">
            Latest 50 deployments across all projects
          </p>
        </div>
      </div>

      {actionError && (
        <div
          role="alert"
          className="flex items-center justify-between gap-3 rounded-lg border border-rose-500/40 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-500"
        >
          <div className="flex items-center gap-2">
            <AlertTriangle className="size-4 shrink-0" />
            <span>{actionError}</span>
          </div>
          <Button
            type="button"
            variant="ghost"
            size="xs"
            onClick={() => setActionError(null)}
            className="text-rose-500 hover:bg-rose-500/10"
          >
            Dismiss
          </Button>
        </div>
      )}

      {/* Active Deployment Queue */}
      <div className="overflow-hidden rounded-lg border border-border bg-card shadow-xs">
        <div className="flex flex-col gap-2 border-b border-border bg-muted/20 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex items-center gap-2">
            <h2 className="text-sm font-semibold text-foreground">
              Active Deployment Queue
            </h2>
            <span className="rounded-full border border-border bg-muted/60 px-2 py-0.5 font-mono text-[11px] text-muted-foreground">
              {queue.length}
            </span>
          </div>

          {queuedItems.length > 0 && (
            <Button
              type="button"
              variant="outline"
              size="xs"
              disabled={isCancellingAllQueued}
              onClick={handleCancelAllQueued}
              className="gap-1.5 border-rose-500/40 font-mono text-xs text-rose-500 hover:border-rose-500 hover:bg-rose-500/10 hover:text-rose-500"
            >
              {isCancellingAllQueued ? (
                <Loader2 className="size-3 animate-spin" />
              ) : (
                <Ban className="size-3" />
              )}
              <span>Cancel All Queued ({queuedItems.length})</span>
            </Button>
          )}
        </div>

        <div className="overflow-x-auto">
          <table className="w-full min-w-[680px] text-left text-xs">
            <thead className="border-b border-border bg-muted/30 font-mono text-[11px] text-muted-foreground uppercase">
              <tr>
                <th className="px-4 py-2.5 font-semibold">Service / Project</th>
                <th className="px-4 py-2.5 font-semibold">Node</th>
                <th className="px-4 py-2.5 font-semibold">Branch / Commit</th>
                <th className="px-4 py-2.5 font-semibold">Status</th>
                <th className="px-4 py-2.5 font-semibold">Started</th>
                <th className="px-4 py-2.5 text-right font-semibold">Action</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {queue.length === 0 ? (
                <tr>
                  <td
                    colSpan={6}
                    className="px-4 py-8 text-center text-xs text-muted-foreground"
                  >
                    No active or queued deployments right now.
                  </td>
                </tr>
              ) : (
                queue.map((dep) => {
                  const isQueued = dep.rawStatus === "queued"
                  return (
                    <tr
                      key={dep.id}
                      className="transition-colors hover:bg-muted/20"
                    >
                      <td className="px-4 py-3">
                        <Link
                          href={serviceHref(dep)}
                          className="font-semibold text-foreground hover:text-primary hover:underline"
                        >
                          {dep.serviceName || dep.serviceSlug || dep.serviceId}
                        </Link>
                        {dep.projectName && (
                          <div className="font-mono text-[11px] text-muted-foreground">
                            {dep.projectName}
                          </div>
                        )}
                      </td>
                      <td className="px-4 py-3 font-mono text-muted-foreground">
                        <span className="inline-flex items-center gap-1.5">
                          <Server className="size-3" />
                          {dep.nodeName || dep.nodeId || "-"}
                        </span>
                      </td>
                      <td className="px-4 py-3 font-mono">
                        <div className="flex items-center gap-1.5 text-foreground">
                          <GitCommit className="size-3 text-muted-foreground" />
                          <span>{formatCommitHash(dep.commitHash)}</span>
                        </div>
                        <div className="mt-0.5 flex items-center gap-1 text-[11px] text-muted-foreground">
                          <GitBranch className="size-3" />
                          <span>{dep.branch || "main"}</span>
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <span
                          className={cn(
                            "inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 font-mono text-[11px] font-medium",
                            isQueued
                              ? "border-amber-500/40 bg-amber-500/10 text-amber-500"
                              : "border-primary/40 bg-primary/10 text-primary"
                          )}
                        >
                          {isQueued ? (
                            <Clock className="size-3" />
                          ) : (
                            <Loader2 className="size-3 animate-spin" />
                          )}
                          <span>
                            {isQueued
                              ? "Queued"
                              : dep.rawStatus === "deploying"
                                ? "Deploying"
                                : "Building"}
                          </span>
                        </span>
                      </td>
                      <td className="px-4 py-3 font-mono text-muted-foreground">
                        {dep.startedAt}
                      </td>
                      <td className="px-4 py-3 text-right">
                        <Button
                          type="button"
                          variant="outline"
                          size="xs"
                          disabled={cancellingId === dep.id}
                          onClick={() => handleCancelOne(dep)}
                          className="gap-1 border-rose-500/40 font-mono text-[11px] text-rose-500 hover:border-rose-500 hover:bg-rose-500/10 hover:text-rose-500"
                        >
                          {cancellingId === dep.id ? (
                            <Loader2 className="size-3 animate-spin" />
                          ) : (
                            <Ban className="size-3" />
                          )}
                          <span>{isQueued ? "Cancel Queue" : "Kill Build"}</span>
                        </Button>
                      </td>
                    </tr>
                  )
                })
              )}
            </tbody>
          </table>
        </div>
      </div>

      {/* Recent Deployments Across Cluster */}
      <div className="overflow-hidden rounded-lg border border-border bg-card shadow-xs">
        <div className="flex flex-col gap-3 border-b border-border bg-muted/20 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex items-center gap-2">
            <h2 className="text-sm font-semibold text-foreground">
              Recent Deployments
            </h2>
            <span className="rounded-full border border-border bg-muted/60 px-2 py-0.5 font-mono text-[11px] text-muted-foreground">
              {filteredRecent.length}
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <fieldset
              aria-label="Filter recent deployments by status"
              className="order-2 flex min-w-0 max-w-full basis-full items-center overflow-x-auto rounded-md border border-border bg-background p-0.5 font-mono text-[11px] [scrollbar-width:none] sm:order-first sm:basis-auto [&::-webkit-scrollbar]:hidden"
            >
              {DEPLOYMENT_STATUS_FILTER_OPTIONS.map((opt) => (
                <button
                  key={opt.value}
                  type="button"
                  onClick={() => setStatusFilter(opt.value)}
                  aria-pressed={statusFilter === opt.value}
                  className={cn(
                    "shrink-0 rounded px-2 py-1 whitespace-nowrap transition-colors",
                    statusFilter === opt.value
                      ? "bg-muted font-semibold text-foreground"
                      : "text-muted-foreground hover:text-foreground"
                  )}
                >
                  {opt.label}
                </button>
              ))}
            </fieldset>

            <div className="relative order-1 flex min-w-0 flex-1 items-center sm:flex-none">
              <Search className="pointer-events-none absolute left-2.5 size-3.5 text-muted-foreground" />
              <Input
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder="Search service, commit..."
                className="h-8 w-full pl-8 text-xs sm:w-48"
              />
            </div>
          </div>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full min-w-[720px] text-left text-xs">
            <thead className="border-b border-border bg-muted/30 font-mono text-[11px] text-muted-foreground uppercase">
              <tr>
                <th className="px-4 py-2.5 font-semibold">Service</th>
                <th className="px-4 py-2.5 font-semibold">Commit / Message</th>
                <th className="px-4 py-2.5 font-semibold">Status</th>
                <th className="px-4 py-2.5 font-semibold">Started</th>
                <th className="px-4 py-2.5 font-semibold">Duration</th>
                <th className="px-4 py-2.5 text-right font-semibold">Action</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {filteredRecent.length === 0 ? (
                <tr>
                  <td
                    colSpan={6}
                    className="px-4 py-8 text-center text-xs text-muted-foreground"
                  >
                    No deployments match the current filter.
                  </td>
                </tr>
              ) : (
                filteredRecent.map((dep) => {
                  const statusMeta = getDeploymentStatusMeta(dep.status)
                  const cancellable = canCancelDeployment(dep)
                  return (
                    <tr
                      key={dep.id}
                      className="transition-colors hover:bg-muted/20"
                    >
                      <td className="px-4 py-3">
                        <Link
                          href={serviceHref(dep)}
                          className="font-semibold text-foreground hover:text-primary hover:underline"
                        >
                          {dep.serviceName || dep.serviceSlug || dep.serviceId}
                        </Link>
                        {dep.projectName && (
                          <div className="font-mono text-[11px] text-muted-foreground">
                            {dep.projectName}
                          </div>
                        )}
                      </td>
                      <td className="px-4 py-3">
                        <div className="flex items-center gap-2 font-mono">
                          <span className="rounded border border-border bg-muted/40 px-1.5 py-0.5 text-[11px] font-semibold">
                            {formatCommitHash(dep.commitHash)}
                          </span>
                          <span className="max-w-xs truncate text-foreground">
                            {dep.message}
                          </span>
                        </div>
                        <div className="mt-0.5 font-mono text-[11px] text-muted-foreground">
                          {dep.branch || "main"} • by {dep.triggerBy}
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <span
                          className={cn(
                            "inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 font-mono text-[11px] font-medium",
                            statusMeta.badgeClass
                          )}
                        >
                          {dep.status === DEPLOYMENT_STATUS.BUILDING ? (
                            <Loader2 className="size-3 animate-spin" />
                          ) : (
                            <span
                              className={cn(
                                "size-1.5 rounded-full",
                                statusMeta.dotClass
                              )}
                            />
                          )}
                          <span>{statusMeta.label}</span>
                        </span>
                      </td>
                      <td className="px-4 py-3 font-mono text-muted-foreground">
                        {dep.startedAt}
                      </td>
                      <td className="px-4 py-3 font-mono text-muted-foreground">
                        {dep.duration}
                      </td>
                      <td className="px-4 py-3 text-right">
                        {cancellable ? (
                          <Button
                            type="button"
                            variant="outline"
                            size="xs"
                            disabled={cancellingId === dep.id}
                            onClick={() => handleCancelOne(dep)}
                            className="gap-1 border-rose-500/40 font-mono text-[11px] text-rose-500 hover:border-rose-500 hover:bg-rose-500/10 hover:text-rose-500"
                          >
                            {cancellingId === dep.id ? (
                              <Loader2 className="size-3 animate-spin" />
                            ) : (
                              <Ban className="size-3" />
                            )}
                            <span>Cancel</span>
                          </Button>
                        ) : (
                          <Link
                            href={serviceHref(dep)}
                            className="font-mono text-[11px] text-primary hover:underline"
                          >
                            Inspect
                          </Link>
                        )}
                      </td>
                    </tr>
                  )
                })
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  )
}

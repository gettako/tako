"use client"

import * as React from "react"
import Link from "next/link"
import type { Route } from "next"
import {
  ArrowsClockwiseIcon,
  CircleNotchIcon,
  ClockIcon,
  GitBranchIcon,
  GitCommitIcon,
  HardDrivesIcon,
  ProhibitIcon,
  WarningIcon,
} from "@phosphor-icons/react"

import {
  DeploymentDot,
  DeploymentSource,
  DeploymentStatusText,
} from "@/components/deployments/deployment-status"
import { CountBadge } from "@/components/ui/count-badge"
import { PageHeader } from "@/components/layout/page-header"
import { Button } from "@/components/ui/button"
import { Pager } from "@/components/ui/pager"
import { usePageNumber } from "@/hooks/use-pages"
import { LoadError } from "@/components/ui/load-error"
import {
  useCancelDeploy,
  useDeploymentQueue,
  useRecentDeployments,
} from "@/hooks/use-deployments"
import { formatCommitHash } from "@/lib/adapters"
import { confirmStopDeploys } from "@/lib/confirm"
import { canCancelDeployment, formatCancelDeploymentError } from "@/lib/status"
import { cn } from "@/lib/utils"
import type { DeploymentRecord } from "@/types/platform"

export function DeploymentsQueueView() {
  const [cancellingId, setCancellingId] = React.useState<string | null>(null)
  const [isCancellingAllQueued, setIsCancellingAllQueued] =
    React.useState(false)
  const [actionError, setActionError] = React.useState<string | null>(null)

  const queueQuery = useDeploymentQueue()
  const [page, setPage] = usePageNumber()
  const recentQuery = useRecentDeployments(page)
  const queue = React.useMemo(() => queueQuery.data ?? [], [queueQuery.data])
  const recent = recentQuery.data?.items ?? []
  const isRefreshing = queueQuery.isFetching || recentQuery.isFetching
  const count = (query: { data?: unknown }, value: number) =>
    query.data ? value : "-"

  const cancelMutation = useCancelDeploy()

  const activeBuilding = React.useMemo(
    () => queue.filter((d) => d.rawStatus !== "queued"),
    [queue]
  )
  const queuedItems = React.useMemo(
    () => queue.filter((d) => d.rawStatus === "queued"),
    [queue]
  )

  const handleRefresh = async () => {
    await Promise.all([queueQuery.refetch(), recentQuery.refetch()])
  }

  const handleCancelOne = async (dep: DeploymentRecord) => {
    if (!dep.id || cancellingId) return
    if (!(await confirmStopDeploys(`the deploy of ${dep.serviceName}`))) return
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
    if (
      !(await confirmStopDeploys(
        queuedItems.length === 1
          ? "the queued deploy"
          : `all ${queuedItems.length} queued deploys`
      ))
    )
      return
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
      <PageHeader
        title="Deployments"
        description="What is building, what waits, and what ran last."
        primary={{
          label: "Refresh",
          icon: ArrowsClockwiseIcon,
          iconClassName: isRefreshing ? "animate-spin text-primary" : undefined,
          variant: "outline",
          onClick: handleRefresh,
          disabled: isRefreshing,
        }}
      />

      {/* Summary Stats */}
      <div className="tk-metrics grid grid-cols-2 border border-border bg-card">
        <div className="bg-card p-3 sm:p-4">
          <div className="flex items-center justify-between font-mono text-xs text-muted-foreground">
            <span>Building</span>
          </div>
          <div className="mt-2 font-heading text-2xl font-bold text-foreground tabular-nums">
            {count(queueQuery, activeBuilding.length)}
          </div>
          <p className="mt-1 hidden text-xs text-muted-foreground sm:block">
            Currently building or deploying on cluster nodes
          </p>
        </div>

        <div className="bg-card p-3 sm:p-4">
          <div className="flex items-center justify-between font-mono text-xs text-muted-foreground">
            <span>Queued</span>
          </div>
          <div className="mt-2 font-heading text-2xl font-bold text-foreground tabular-nums">
            {count(queueQuery, queuedItems.length)}
          </div>
          <p className="mt-1 hidden text-xs text-muted-foreground sm:block">
            Waiting for a build slot on target nodes
          </p>
        </div>
      </div>

      {actionError && (
        <div
          role="alert"
          className="flex items-center justify-between gap-3 border border-rose-500/40 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-500"
        >
          <div className="flex items-center gap-2">
            <WarningIcon className="size-4 shrink-0" />
            <span>{actionError}</span>
          </div>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => setActionError(null)}
            className="text-rose-500 hover:bg-rose-500/10"
          >
            Dismiss
          </Button>
        </div>
      )}

      {/* Active Deployment Queue */}
      <div className="tk-enter overflow-hidden border border-border bg-card">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-4 py-3">
          <div className="flex items-center gap-2">
            <h2 className="text-sm font-semibold text-foreground">
              Active Deployment Queue
            </h2>
            <CountBadge>{count(queueQuery, queue.length)}</CountBadge>
          </div>

          {queuedItems.length > 0 && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={isCancellingAllQueued}
              onClick={handleCancelAllQueued}
              className="border-rose-500/40 text-rose-500 hover:border-rose-500 hover:bg-rose-500/10 hover:text-rose-500"
            >
              {isCancellingAllQueued ? (
                <CircleNotchIcon className="animate-spin" />
              ) : (
                <ProhibitIcon />
              )}
              <span>Cancel All Queued ({queuedItems.length})</span>
            </Button>
          )}
        </div>

        {queueQuery.error && (
          <div className="p-4">
            <LoadError what="the deployment queue" query={queueQuery} />
          </div>
        )}
        {!queueQuery.data && queueQuery.error ? null : queue.length === 0 ? (
          <p className="px-4 py-6 text-sm text-muted-foreground">
            {queueQuery.data
              ? "No active or queued deployments right now."
              : "Loading..."}
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-border tk-label text-muted-foreground">
                <tr>
                  <th className="px-4 py-2.5 font-semibold">
                    Service / Project
                  </th>
                  <th className="hidden px-4 py-2.5 font-semibold md:table-cell">
                    Node
                  </th>
                  <th className="hidden px-4 py-2.5 font-semibold md:table-cell">
                    Branch / Commit
                  </th>
                  <th className="px-4 py-2.5 font-semibold">Status</th>
                  <th className="hidden px-4 py-2.5 font-semibold md:table-cell">
                    Started
                  </th>
                  <th className="px-4 py-2.5 text-right font-semibold">
                    Action
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border">
                {queue.map((dep) => {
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
                          <div className="font-mono text-xs text-muted-foreground">
                            {dep.projectName}
                          </div>
                        )}
                      </td>
                      <td className="hidden px-4 py-3 font-mono text-muted-foreground md:table-cell">
                        <span className="inline-flex items-center gap-1.5">
                          <HardDrivesIcon className="size-3" />
                          {dep.nodeName || dep.nodeId || "-"}
                        </span>
                      </td>
                      <td className="hidden px-4 py-3 font-mono md:table-cell">
                        <div className="flex items-center gap-1.5 text-foreground">
                          <GitCommitIcon className="size-3 text-muted-foreground" />
                          <span>{formatCommitHash(dep.commitHash)}</span>
                        </div>
                        <div className="mt-0.5 flex items-center gap-1 text-xs text-muted-foreground">
                          <GitBranchIcon className="size-3" />
                          <span>{dep.branch || "main"}</span>
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <span
                          className={cn(
                            "inline-flex items-center gap-1.5 border px-2.5 py-0.5 font-mono text-xs font-medium",
                            isQueued
                              ? "border-amber-500/40 bg-amber-500/10 text-amber-500"
                              : "border-border bg-muted text-primary"
                          )}
                        >
                          {isQueued ? (
                            <ClockIcon className="size-3" />
                          ) : (
                            <CircleNotchIcon className="size-3 animate-spin" />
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
                      <td className="hidden px-4 py-3 font-mono text-muted-foreground md:table-cell">
                        {dep.startedAt}
                      </td>
                      <td className="px-4 py-3 text-right">
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-sm"
                          title={isQueued ? "Cancel Queue" : "Kill Build"}
                          aria-label={isQueued ? "Cancel Queue" : "Kill Build"}
                          disabled={cancellingId === dep.id}
                          onClick={() => handleCancelOne(dep)}
                          className="text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                        >
                          {cancellingId === dep.id ? (
                            <CircleNotchIcon className="animate-spin" />
                          ) : (
                            <ProhibitIcon />
                          )}
                        </Button>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <div className="tk-enter overflow-hidden border border-border bg-card">
        <h2 className="border-b border-border px-4 py-3 text-sm font-medium text-foreground">
          Recent Deployments
        </h2>
        {recentQuery.error && (
          <div className="p-4">
            <LoadError what="the recent deployments" query={recentQuery} />
          </div>
        )}
        <table className="w-full text-left text-xs">
          <thead className="border-b border-border tk-label text-muted-foreground max-sm:hidden">
            <tr>
              <th className="px-4 py-2.5 md:w-1/3">Service</th>
              <th className="hidden px-4 py-2.5 md:table-cell">Deployment</th>
              <th className="hidden px-4 py-2.5 sm:table-cell">Started</th>
              <th className="hidden px-4 py-2.5 sm:table-cell">Duration</th>
              <th className="max-sm:hidden">
                <span className="sr-only">Actions</span>
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border">
            {!recentQuery.data && recentQuery.error ? null : recent.length ===
              0 ? (
              <tr>
                <td
                  colSpan={5}
                  className="px-4 py-8 text-center text-muted-foreground"
                >
                  {recentQuery.data ? "No deployments yet." : "Loading..."}
                </td>
              </tr>
            ) : (
              recent.map((dep) => (
                <tr
                  key={dep.id}
                  className="relative transition-colors hover:bg-muted/20"
                >
                  <td className="w-full max-w-0 px-4 py-3 md:w-1/3">
                    <div className="flex items-center gap-3">
                      <DeploymentDot status={dep.status} />
                      <div className="min-w-0 flex-1">
                        {/* The link covers the row. */}
                        <Link
                          href={serviceHref(dep)}
                          className="block truncate text-sm font-medium text-foreground after:absolute after:inset-0"
                        >
                          {dep.serviceName || dep.serviceSlug || dep.serviceId}
                        </Link>
                        <div className="mt-0.5 flex gap-x-3 whitespace-nowrap text-muted-foreground">
                          <DeploymentStatusText status={dep.status} />
                          {dep.projectName && (
                            <span className="truncate">{dep.projectName}</span>
                          )}
                          <span className="ml-auto sm:hidden">
                            {dep.startedAt}
                          </span>
                        </div>
                      </div>
                    </div>
                  </td>
                  <td className="hidden w-1/2 max-w-0 px-4 py-3 md:table-cell">
                    <p className="truncate text-foreground" title={dep.message}>
                      {dep.message}
                    </p>
                    <div className="mt-0.5 flex flex-wrap gap-x-3 text-muted-foreground">
                      <DeploymentSource dep={dep} />
                    </div>
                  </td>
                  <td className="hidden px-4 py-3 whitespace-nowrap text-muted-foreground sm:table-cell">
                    {dep.startedAt}
                  </td>
                  <td className="hidden px-4 py-3 whitespace-nowrap text-muted-foreground tabular-nums sm:table-cell">
                    {dep.duration}
                  </td>
                  {/* On a phone the queue above has the same button. */}
                  <td className="text-right max-sm:hidden [&:not(:empty)]:py-2 [&:not(:empty)]:pr-4">
                    {canCancelDeployment(dep) && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        title="Cancel"
                        aria-label="Cancel"
                        disabled={cancellingId === dep.id}
                        onClick={() => handleCancelOne(dep)}
                        className="relative z-10 text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                      >
                        {cancellingId === dep.id ? (
                          <CircleNotchIcon className="animate-spin" />
                        ) : (
                          <ProhibitIcon />
                        )}
                      </Button>
                    )}
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>

      <Pager
        page={page}
        isLoading={recentQuery.isPlaceholderData}
        onNewer={page > 1 ? () => setPage(page - 1) : undefined}
        onOlder={
          recentQuery.data?.hasOlder ? () => setPage(page + 1) : undefined
        }
      />
    </div>
  )
}

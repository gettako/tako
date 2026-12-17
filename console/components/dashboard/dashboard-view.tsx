"use client"

import * as React from "react"
import Link from "next/link"
import {
  Activity,
  AlertTriangle,
  ArrowRight,
  ArrowUpRight,
  Layers,
  Plus,
  Radio,
  ScrollText,
  Server,
  ShieldCheck,
} from "lucide-react"

import { AddNodeDialog } from "@/components/nodes/add-node-dialog"
import { NodeCard } from "@/components/nodes/node-card"
import { CreateProjectDialog } from "@/components/projects/create-project-dialog"
import { Button } from "@/components/ui/button"
import { EmptyState } from "@/components/ui/empty-state"
import { usePlatformData } from "@/context/platform-data-context"
import { formatDateTime, sortNodes } from "@/lib/adapters"
import { cn } from "@/lib/utils"
import { NODE_STATUS, SERVICE_STATUS } from "@/types/platform"

const FLEET_PREVIEW_COUNT = 4

function cpuTone(percent: number): string {
  if (percent > 80) return "#ef4444"
  if (percent > 60) return "#f59e0b"
  return "var(--primary)"
}

function formatRelativeTime(timestamp: string): string {
  try {
    const diffMs = Date.now() - new Date(timestamp).getTime()
    if (Number.isNaN(diffMs)) return formatDateTime(timestamp)
    if (diffMs < 0) return "just now"
    const diffSec = Math.floor(diffMs / 1000)
    if (diffSec < 60) return "just now"
    const diffMin = Math.floor(diffSec / 60)
    if (diffMin < 60) return `${diffMin}m ago`
    const diffHours = Math.floor(diffMin / 60)
    if (diffHours < 24) return `${diffHours}h ago`
    const diffDays = Math.floor(diffHours / 24)
    return `${diffDays}d ago`
  } catch {
    return formatDateTime(timestamp)
  }
}

export function DashboardView() {
  const { nodes, projects, services, auditLogs } = usePlatformData()

  const [addNodeOpen, setAddNodeOpen] = React.useState(false)
  const [createProjectOpen, setCreateProjectOpen] = React.useState(false)

  // Aggregates & cluster health calculations
  const onlineNodes = React.useMemo(
    () => nodes.filter((n) => n.status === NODE_STATUS.ONLINE),
    [nodes]
  )
  const degradedNodes = React.useMemo(
    () => nodes.filter((n) => n.status === NODE_STATUS.DEGRADED),
    [nodes]
  )
  const offlineNodes = React.useMemo(
    () => nodes.filter((n) => n.status === NODE_STATUS.OFFLINE),
    [nodes]
  )
  const runningServices = React.useMemo(
    () => services.filter((s) => s.status === SERVICE_STATUS.RUNNING),
    [services]
  )
  const failedServices = React.useMemo(
    () => services.filter((s) => s.status === SERVICE_STATUS.FAILED),
    [services]
  )
  const deployingServices = React.useMemo(
    () => services.filter((s) => s.status === SERVICE_STATUS.DEPLOYING),
    [services]
  )

  const totalCores = nodes.reduce((acc, n) => acc + n.totalCores, 0)
  const totalMemory = nodes.reduce((acc, n) => acc + n.totalMemoryGb, 0)

  const avgCpu =
    onlineNodes.length > 0
      ? Math.round(
          onlineNodes.reduce((acc, n) => acc + n.cpuPercent, 0) /
            onlineNodes.length
        )
      : 0
  const avgMem =
    onlineNodes.length > 0
      ? Math.round(
          onlineNodes.reduce((acc, n) => acc + n.memoryPercent, 0) /
            onlineNodes.length
        )
      : 0
  const avgLatency =
    onlineNodes.length > 0
      ? Math.max(
          1,
          Math.round(
            onlineNodes.reduce((acc, n) => acc + (n.grpcLatencyMs || 0), 0) /
              onlineNodes.length
          )
        )
      : null

  // Stable fleet order: master always first, the rest alphabetically by
  // name — never by status or load, which change on every poll and would
  // make the list reorder itself under the person's cursor. See
  // lib/adapters.ts#sortNodes; the API layer already returns nodes in this
  // order, this memo just keeps the dashboard's own slice in sync with it.
  const sortedNodes = React.useMemo(() => sortNodes(nodes), [nodes])

  // Recent 7 audit events (newest first, deterministic tie-breaker)
  const recentLogs = React.useMemo(() => {
    return [...auditLogs]
      .sort((a, b) => {
        const diff =
          new Date(b.timestamp).getTime() - new Date(a.timestamp).getTime()
        if (diff !== 0 && !Number.isNaN(diff)) return diff
        return b.id.localeCompare(a.id)
      })
      .slice(0, 7)
  }, [auditLogs])

  const hasData = nodes.length > 0 || projects.length > 0

  const clusterStatus = React.useMemo(() => {
    if (offlineNodes.length > 0 || failedServices.length > 0) {
      const issues: string[] = []
      if (offlineNodes.length > 0) {
        issues.push(
          `${offlineNodes.length} node${offlineNodes.length > 1 ? "s" : ""} offline`
        )
      }
      if (failedServices.length > 0) {
        issues.push(
          `${failedServices.length} service${failedServices.length > 1 ? "s" : ""} failed`
        )
      }
      return {
        label: issues.join(" • "),
        dotClass: "bg-destructive",
        badgeClass: "border-destructive/30 bg-destructive/10 text-destructive",
      }
    }
    if (degradedNodes.length > 0) {
      return {
        label: `${degradedNodes.length} node${degradedNodes.length > 1 ? "s" : ""} degraded`,
        dotClass: "bg-amber-500",
        badgeClass: "border-amber-500/30 bg-amber-500/10 text-amber-500",
      }
    }
    if (deployingServices.length > 0) {
      return {
        label: `Deploying ${deployingServices.length} workload${deployingServices.length > 1 ? "s" : ""}...`,
        dotClass: "animate-pulse bg-blue-500",
        badgeClass: "border-blue-500/30 bg-blue-500/10 text-blue-500",
      }
    }
    if (nodes.length > 0 || services.length > 0) {
      return {
        label: "All systems operational",
        dotClass: "bg-emerald-500",
        badgeClass: "border-emerald-500/30 bg-emerald-500/10 text-emerald-500",
      }
    }
    return {
      label: "Zero workloads deployed",
      dotClass: "bg-muted-foreground",
      badgeClass: "border-border bg-muted/40 text-muted-foreground",
    }
  }, [
    nodes.length,
    services.length,
    offlineNodes.length,
    degradedNodes.length,
    failedServices.length,
    deployingServices.length,
  ])

  return (
    <div className="space-y-6">
      {/* Page Title & Focused Primary Actions */}
      <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <div className="space-y-1">
          <div className="flex items-center gap-2.5">
            <h1 className="text-xl font-bold tracking-tight text-foreground sm:text-2xl">
              Cluster Telemetry & Control
            </h1>
            <div
              className={cn(
                "inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 font-mono text-[11px] font-medium tracking-wide",
                clusterStatus.badgeClass
              )}
            >
              <span
                className={cn("size-1.5 rounded-full", clusterStatus.dotClass)}
              />
              <span>{clusterStatus.label}</span>
            </div>
          </div>
          <p className="text-xs text-muted-foreground">
            Real-time gRPC edge telemetry coordination and container deployment
            platform.
          </p>
        </div>

        <div className="flex items-center gap-4">
          <button
            type="button"
            onClick={() => setAddNodeOpen(true)}
            className="text-xs font-medium text-muted-foreground transition-colors hover:text-primary"
          >
            + Connect Node
          </button>

          <Button
            size="sm"
            onClick={() => setCreateProjectOpen(true)}
            className="gap-1.5 text-xs"
          >
            <Plus className="size-3.5" />
            <span>New Project</span>
          </Button>
        </div>
      </div>

      {/* Aggregate Metric Cards (Unified Telemetry Strip) */}
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
        {/* Edge Nodes */}
        <div className="flex flex-col justify-between rounded-lg border border-border bg-card p-4 shadow-xs transition-colors hover:border-border/80">
          <div>
            <div className="flex items-center justify-between font-mono text-xs text-muted-foreground">
              <span>Edge Fleet</span>
              <Server className="size-4 text-primary" />
            </div>
            <div className="mt-2 flex items-baseline gap-2">
              <span className="font-mono text-2xl font-bold text-foreground">
                {onlineNodes.length}
                <span className="text-base font-normal text-muted-foreground">
                  /{nodes.length}
                </span>
              </span>
              <span className="font-mono text-xs text-muted-foreground">
                online
              </span>
            </div>
            {nodes.length > 0 && (
              <div className="mt-2 h-1 w-full overflow-hidden rounded-full bg-muted">
                <div
                  className="h-full rounded-full bg-emerald-500 transition-all duration-300"
                  style={{
                    width: `${(onlineNodes.length / nodes.length) * 100}%`,
                  }}
                />
              </div>
            )}
          </div>
          <div className="mt-3 flex items-center justify-between border-t border-border/50 pt-2.5 font-mono text-[11px] text-muted-foreground">
            <span>
              {totalCores} vCPUs • {totalMemory} GB RAM
            </span>
            <Link
              href="/nodes"
              className="inline-flex items-center gap-1 font-medium text-primary hover:underline"
            >
              <span>View Fleet</span>
              <ArrowUpRight className="size-3" />
            </Link>
          </div>
        </div>

        {/* Workloads & Services */}
        <div className="flex flex-col justify-between rounded-lg border border-border bg-card p-4 shadow-xs transition-colors hover:border-border/80">
          <div>
            <div className="flex items-center justify-between font-mono text-xs text-muted-foreground">
              <span>Workloads & Services</span>
              <Layers
                className={cn(
                  "size-4",
                  failedServices.length > 0
                    ? "text-destructive"
                    : deployingServices.length > 0
                      ? "text-blue-500"
                      : "text-emerald-500"
                )}
              />
            </div>
            <div className="mt-2 flex items-baseline gap-2">
              <span className="font-mono text-2xl font-bold text-foreground">
                {runningServices.length}
                <span className="text-base font-normal text-muted-foreground">
                  /{services.length}
                </span>
              </span>
              {failedServices.length > 0 ? (
                <span className="font-mono text-xs font-medium text-destructive">
                  {failedServices.length} failed
                </span>
              ) : deployingServices.length > 0 ? (
                <span className="font-mono text-xs text-blue-500">
                  {deployingServices.length} deploying
                </span>
              ) : (
                <span className="font-mono text-xs text-emerald-500">
                  running
                </span>
              )}
            </div>
          </div>
          <div className="mt-3 flex items-center justify-between border-t border-border/50 pt-2.5 font-mono text-[11px] text-muted-foreground">
            <span>
              {projects.length} project{projects.length === 1 ? "" : "s"}
            </span>
            <Link
              href="/projects"
              className="inline-flex items-center gap-1 font-medium text-primary hover:underline"
            >
              <span>Projects</span>
              <ArrowUpRight className="size-3" />
            </Link>
          </div>
        </div>

        {/* Compute Load */}
        <div className="flex flex-col justify-between rounded-lg border border-border bg-card p-4 shadow-xs transition-colors hover:border-border/80">
          <div>
            <div className="flex items-center justify-between font-mono text-xs text-muted-foreground">
              <span>Compute Load</span>
              <Activity className="size-4 text-blue-500" />
            </div>
            <div className="mt-2 flex items-center gap-3">
              <div
                className="flex size-11 shrink-0 items-center justify-center rounded-full"
                style={{
                  background: `conic-gradient(${cpuTone(avgCpu)} ${avgCpu}%, var(--muted) ${avgCpu}% 100%)`,
                }}
              >
                <div className="flex size-8 items-center justify-center rounded-full bg-card font-mono text-[10px] font-bold text-foreground">
                  {avgCpu}%
                </div>
              </div>
              <span className="font-mono text-xs text-muted-foreground">
                CPU avg
                <br />
                across fleet
              </span>
            </div>
          </div>
          <div className="mt-3 flex items-center justify-between border-t border-border/50 pt-2.5 font-mono text-[11px] text-muted-foreground">
            <span>{avgMem}% RAM utilized</span>
            <Link
              href="/monitor"
              className="inline-flex items-center gap-1 font-medium text-blue-500 hover:underline"
            >
              <span>Monitor</span>
              <ArrowUpRight className="size-3" />
            </Link>
          </div>
        </div>

        {/* Ingress & gRPC Stream */}
        <div className="flex flex-col justify-between rounded-lg border border-border bg-card p-4 shadow-xs transition-colors hover:border-border/80">
          <div>
            <div className="flex items-center justify-between font-mono text-xs text-muted-foreground">
              <span>gRPC & Ingress</span>
              <Radio
                className={cn(
                  "size-4",
                  onlineNodes.length > 0
                    ? "animate-pulse text-emerald-500"
                    : "text-muted-foreground"
                )}
              />
            </div>
            <div className="mt-2 flex items-baseline gap-2">
              <span className="font-mono text-2xl font-bold text-foreground">
                {avgLatency !== null ? `${avgLatency}ms` : "Offline"}
              </span>
              <span
                className={cn(
                  "font-mono text-xs",
                  onlineNodes.length > 0
                    ? "text-emerald-500"
                    : "text-muted-foreground"
                )}
              >
                {onlineNodes.length > 0 ? "Stream live" : "No nodes"}
              </span>
            </div>
          </div>
          <div className="mt-3 flex items-center justify-between border-t border-border/50 pt-2.5 font-mono text-[11px] text-muted-foreground">
            <span>HTTP telemetry active</span>
            <Link
              href="/live"
              className="inline-flex shrink-0 items-center gap-1 font-medium text-emerald-500 hover:underline"
            >
              <span>Live Feed</span>
              <ArrowUpRight className="size-3" />
            </Link>
          </div>
        </div>
      </div>

      {/* Empty State */}
      {!hasData && (
        <EmptyState
          icon={Server}
          title="Cluster Has No Active Workloads"
          description="Connect your first edge agent to start deploying services across the fleet."
          actionLabel="Connect Edge Node"
          onAction={() => setAddNodeOpen(true)}
        />
      )}

      {/* Failing Workloads Exception Alert (Progressive Disclosure) */}
      {failedServices.length > 0 && (
        <div className="rounded-lg border border-destructive/30 bg-destructive/5 p-4 shadow-xs">
          <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex items-center gap-2.5">
              <AlertTriangle className="size-4 shrink-0 text-destructive" />
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-mono text-xs font-semibold text-destructive">
                  Workload Degradation:
                </span>
                <span className="text-xs text-foreground">
                  {failedServices.length} service
                  {failedServices.length > 1 ? "s" : ""} in failed state
                </span>
              </div>
            </div>
            <Link
              href="/projects"
              className="inline-flex items-center gap-1 font-mono text-xs font-medium text-destructive hover:underline"
            >
              <span>Manage in Projects</span>
              <ArrowRight className="size-3" />
            </Link>
          </div>

          <div className="mt-3 divide-y divide-destructive/15 rounded border border-destructive/20 bg-background/50">
            {failedServices.slice(0, 3).map((service) => (
              <div
                key={service.id}
                className="flex items-center justify-between gap-3 px-3 py-2 text-xs"
              >
                <div className="flex items-center gap-2">
                  <span className="size-1.5 rounded-full bg-destructive" />
                  <span className="font-mono font-medium text-foreground">
                    {service.name}
                  </span>
                  {service.targetNodeName && (
                    <span className="font-mono text-[11px] text-muted-foreground">
                      on {service.targetNodeName}
                    </span>
                  )}
                </div>
                <Link
                  href={`/projects/${service.projectId}/services/${service.id}`}
                  className="font-mono text-[11px] font-medium text-destructive hover:underline"
                >
                  Inspect Logs →
                </Link>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Operations Core (Two-Column High-Signal Grid) */}
      {hasData && (
        <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
          {/* Left Column: Edge Fleet Hotspots & Distribution */}
          <section className="flex flex-col rounded-lg border border-border bg-card lg:col-span-7">
            <div className="flex items-center justify-between border-b border-border/60 px-4 py-3 sm:px-5">
              <div className="flex items-center gap-2">
                <Server className="size-4 text-primary" />
                <h2 className="text-sm font-semibold text-foreground">
                  Fleet Status & Hotspots
                </h2>
                <span className="rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground">
                  {nodes.length}
                </span>
              </div>
              <Link
                href="/nodes"
                className="inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline"
              >
                <span>Manage all nodes</span>
                <ArrowRight className="size-3" />
              </Link>
            </div>

            {/* Health segment bar */}
            {nodes.length > 0 && (
              <div className="border-b border-border/40 px-4 py-2.5 sm:px-5">
                <div className="flex items-center justify-between font-mono text-[11px] text-muted-foreground">
                  <div className="flex items-center gap-3">
                    <span className="flex items-center gap-1">
                      <span className="size-2 rounded-full bg-emerald-500" />
                      {onlineNodes.length} Online
                    </span>
                    {degradedNodes.length > 0 && (
                      <span className="flex items-center gap-1">
                        <span className="size-2 rounded-full bg-amber-500" />
                        {degradedNodes.length} Degraded
                      </span>
                    )}
                    {offlineNodes.length > 0 && (
                      <span className="flex items-center gap-1">
                        <span className="size-2 rounded-full bg-destructive" />
                        {offlineNodes.length} Offline
                      </span>
                    )}
                  </div>
                  <span>{nodes.length} registered</span>
                </div>
                <div className="mt-2 flex h-1.5 w-full overflow-hidden rounded-full bg-muted">
                  {onlineNodes.length > 0 && (
                    <div
                      style={{
                        width: `${(onlineNodes.length / nodes.length) * 100}%`,
                      }}
                      className="bg-emerald-500"
                    />
                  )}
                  {degradedNodes.length > 0 && (
                    <div
                      style={{
                        width: `${(degradedNodes.length / nodes.length) * 100}%`,
                      }}
                      className="bg-amber-500"
                    />
                  )}
                  {offlineNodes.length > 0 && (
                    <div
                      style={{
                        width: `${(offlineNodes.length / nodes.length) * 100}%`,
                      }}
                      className="bg-destructive"
                    />
                  )}
                </div>
              </div>
            )}

            {/* Fleet cards — master first, then alphabetical; see sortedNodes */}
            <div className="p-4 sm:p-5">
              {nodes.length > 0 ? (
                <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                  {sortedNodes.slice(0, FLEET_PREVIEW_COUNT).map((node) => (
                    <NodeCard key={node.id} node={node} />
                  ))}
                </div>
              ) : (
                <div className="py-8 text-center text-xs text-muted-foreground">
                  No edge nodes connected yet.
                </div>
              )}
            </div>

            {nodes.length > FLEET_PREVIEW_COUNT && (
              <div className="border-t border-border/40 p-2.5 text-center">
                <Link
                  href="/nodes"
                  className="font-mono text-xs text-muted-foreground transition-colors hover:text-primary"
                >
                  +{nodes.length - FLEET_PREVIEW_COUNT} more edge nodes in
                  fleet →
                </Link>
              </div>
            )}
          </section>

          {/* Right Column: Recent Activity & Audit Trail */}
          <section className="flex flex-col rounded-lg border border-border bg-card lg:col-span-5">
            <div className="flex items-center justify-between border-b border-border/60 px-4 py-3 sm:px-5">
              <div className="flex items-center gap-2">
                <ScrollText className="size-4 text-primary" />
                <h2 className="text-sm font-semibold text-foreground">
                  Recent Platform Activity
                </h2>
              </div>
              <Link
                href="/audit-logs"
                className="inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline"
              >
                <span>Audit trail</span>
                <ArrowRight className="size-3" />
              </Link>
            </div>

            <div className="px-4 py-3 sm:px-5">
              {recentLogs.map((entry, index) => {
                const isSuccess = entry.status === "success"
                const isLast = index === recentLogs.length - 1
                return (
                  <div key={entry.id} className="grid grid-cols-[14px_1fr] gap-3">
                    <div className="flex flex-col items-center">
                      <span
                        className={cn(
                          "mt-1.5 size-1.5 shrink-0 rounded-full",
                          isSuccess ? "bg-emerald-500" : "bg-destructive"
                        )}
                      />
                      {!isLast && (
                        <span className="mt-1 w-px flex-1 bg-border" />
                      )}
                    </div>

                    <div className={cn("min-w-0", isLast ? "pb-1" : "pb-4")}>
                      <div className="flex items-center justify-between gap-2">
                        <span className="truncate font-mono text-xs font-medium text-foreground">
                          {entry.action}
                        </span>
                        <span className="shrink-0 font-mono text-[10px] text-muted-foreground">
                          {formatRelativeTime(entry.timestamp)}
                        </span>
                      </div>
                      <p className="mt-0.5 truncate text-[11px] text-muted-foreground">
                        {entry.details ||
                          `${entry.actor.name} on ${entry.target}`}
                      </p>
                    </div>
                  </div>
                )
              })}

              {recentLogs.length === 0 && (
                <div className="flex flex-col items-center justify-center p-8 text-center">
                  <ShieldCheck className="size-8 text-muted-foreground/60" />
                  <p className="mt-2 text-xs font-medium text-foreground">
                    All workloads operating normally
                  </p>
                  <p className="mt-0.5 text-[11px] text-muted-foreground">
                    No recent mutation or warning events logged.
                  </p>
                </div>
              )}
            </div>

            <div className="mt-auto border-t border-border/40 p-2.5 text-center">
              <Link
                href="/audit-logs"
                className="font-mono text-xs text-muted-foreground transition-colors hover:text-primary"
              >
                View complete audit log stream →
              </Link>
            </div>
          </section>
        </div>
      )}

      {/* Dialogs for Quick Creation */}
      <AddNodeDialog open={addNodeOpen} onOpenChange={setAddNodeOpen} />
      <CreateProjectDialog
        open={createProjectOpen}
        onOpenChange={setCreateProjectOpen}
      />
    </div>
  )
}

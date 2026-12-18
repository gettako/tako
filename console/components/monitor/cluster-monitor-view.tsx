"use client"

import * as React from "react"
import {
  Activity,
  Cpu,
  Layers,
  Maximize2,
  Pause,
  Play,
  RefreshCw,
  Server,
} from "lucide-react"

import { PageHeader } from "@/components/layout/page-header"
import { ClusterCharts } from "@/components/monitor/cluster-charts"
import { EmptyState } from "@/components/ui/empty-state"
import { usePlatformData } from "@/context/platform-data-context"
import { sumTotalMemoryGb } from "@/lib/adapters"
import { cn } from "@/lib/utils"
import { NODE_STATUS } from "@/types/platform"

export function ClusterMonitorView() {
  const { nodes, refresh } = usePlatformData()
  const [isStreaming, setIsStreaming] = React.useState(true)
  const [isRefreshing, setIsRefreshing] = React.useState(false)

  const handleRefresh = async () => {
    setIsRefreshing(true)
    try {
      await refresh()
    } finally {
      setIsRefreshing(false)
    }
  }

  const totalCores = nodes.reduce((acc, n) => acc + n.totalCores, 0)
  const totalMemoryGb = sumTotalMemoryGb(nodes)
  const avgCpuPercent =
    nodes.length > 0
      ? Math.round(
          nodes.reduce((acc, n) => acc + n.cpuPercent, 0) / nodes.length
        )
      : 0
  const avgMemoryPercent =
    nodes.length > 0
      ? Math.round(
          nodes.reduce((acc, n) => acc + n.memoryPercent, 0) / nodes.length
        )
      : 0
  const totalContainers = nodes.reduce((acc, n) => acc + n.runningContainers, 0)
  const onlineNodes = nodes.filter((n) => n.status === NODE_STATUS.ONLINE)
  const offlineNodes = nodes.filter((n) => n.status === NODE_STATUS.OFFLINE)

  if (nodes.length === 0) {
    return (
      <div className="space-y-6">
        <PageHeader
          title="Cluster Monitor"
          description="Aggregate compute, memory and container figures for every node."
        />

        <EmptyState
          icon={Activity}
          title="No Connected Nodes"
          description="No node has connected to the master yet."
          actionLabel="Connect Node"
          onAction={() => window.location.assign("/nodes")}
        />
      </div>
    )
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title="Cluster Monitor"
        description="Aggregate compute, memory and container figures, and resource trends for every node."
        secondary={[
          {
            label: "Live Wall",
            icon: Maximize2,
            iconClassName: "text-emerald-500",
            href: "/live?from=monitor",
          },
          isStreaming
            ? {
                label: "Pause Updates",
                icon: Pause,
                iconClassName: "text-amber-500",
                onClick: () => setIsStreaming(false),
              }
            : {
                label: "Resume Updates",
                icon: Play,
                iconClassName: "text-emerald-500",
                onClick: () => setIsStreaming(true),
              },
          {
            label: "Refresh",
            icon: RefreshCw,
            iconClassName: isRefreshing ? "animate-spin" : undefined,
            onClick: handleRefresh,
            disabled: isRefreshing,
          },
        ]}
      />

      <div className="space-y-6">
        {/* Cluster Aggregate KPIs */}
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
          {/* Total Cluster CPU */}
          <div className="rounded-lg border border-border bg-card p-4 shadow-xs">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span className="font-medium text-foreground">
                Cluster Compute
              </span>
              <Cpu className="size-4 text-primary" />
            </div>
            <div className="mt-3 flex items-baseline justify-between font-mono">
              <span className="text-2xl font-bold text-foreground">
                {avgCpuPercent}%
              </span>
              <span className="text-xs text-muted-foreground">
                {totalCores} Total Cores
              </span>
            </div>
            <div className="mt-3 h-2 w-full overflow-hidden rounded-full bg-muted">
              <div
                className={cn(
                  "h-full rounded-full transition-all duration-300",
                  avgCpuPercent > 80
                    ? "bg-destructive"
                    : avgCpuPercent > 60
                      ? "bg-amber-500"
                      : "bg-primary"
                )}
                style={{ width: `${avgCpuPercent}%` }}
              />
            </div>
            <div className="mt-3 flex justify-between font-mono text-[11px] text-muted-foreground">
              <span>Aggregated across</span>
              <span className="font-medium text-foreground">
                {nodes.length} {nodes.length === 1 ? "Node" : "Nodes"}
              </span>
            </div>
          </div>

          {/* Total Cluster Memory */}
          <div className="rounded-lg border border-border bg-card p-4 shadow-xs">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span className="font-medium text-foreground">
                Cluster Memory
              </span>
              <Server className="size-4 text-emerald-500" />
            </div>
            <div className="mt-3 flex items-baseline justify-between font-mono">
              <span className="text-2xl font-bold text-foreground">
                {avgMemoryPercent}%
              </span>
              <span className="text-xs text-muted-foreground">
                {totalMemoryGb} GB Capacity
              </span>
            </div>
            <div className="mt-3 h-2 w-full overflow-hidden rounded-full bg-muted">
              <div
                className={cn(
                  "h-full rounded-full transition-all duration-300",
                  avgMemoryPercent > 80
                    ? "bg-destructive"
                    : avgMemoryPercent > 60
                      ? "bg-amber-500"
                      : "bg-emerald-500"
                )}
                style={{ width: `${avgMemoryPercent}%` }}
              />
            </div>
            <div className="mt-3 flex justify-between font-mono text-[11px] text-muted-foreground">
              <span>Total Used Approx</span>
              <span className="font-medium text-foreground">
                {((totalMemoryGb * avgMemoryPercent) / 100).toFixed(0)} GB
              </span>
            </div>
          </div>

          {/* Running Containers */}
          <div className="rounded-lg border border-border bg-card p-4 shadow-xs">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span className="font-medium text-foreground">
                Supervised Containers
              </span>
              <Layers className="size-4 text-primary" />
            </div>
            <div className="mt-3 flex items-baseline justify-between font-mono">
              <span className="text-2xl font-bold text-foreground">
                {totalContainers}
              </span>
              <span className="text-xs text-muted-foreground">
                across {nodes.length} {nodes.length === 1 ? "node" : "nodes"}
              </span>
            </div>
          </div>
          {/* Node health */}
          <div className="rounded-lg border border-border bg-card p-4 shadow-xs">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span className="font-medium text-foreground">Nodes</span>
              <Activity className="size-4 text-emerald-500" />
            </div>
            <div className="mt-3 flex items-baseline justify-between font-mono">
              <span className="text-2xl font-bold text-foreground">
                {onlineNodes.length}/{nodes.length}
              </span>
              <span
                className={cn(
                  "text-xs",
                  offlineNodes.length > 0
                    ? "text-destructive"
                    : "text-emerald-500"
                )}
              >
                {offlineNodes.length > 0
                  ? `${offlineNodes.length} offline`
                  : "all online"}
              </span>
            </div>
            <div className="mt-3 h-2 w-full overflow-hidden rounded-full bg-muted">
              <div
                className="h-full rounded-full bg-emerald-500 transition-all duration-300"
                style={{
                  width: `${(onlineNodes.length / nodes.length) * 100}%`,
                }}
              />
            </div>
            <div className="mt-3 flex justify-between font-mono text-[11px] text-muted-foreground">
              <span>Agents connected</span>
              <span className="font-medium text-foreground">
                {nodes.filter((n) => n.agentConnected).length}
              </span>
            </div>
          </div>
        </div>

        <ClusterCharts nodes={nodes} isStreaming={isStreaming} />
      </div>
    </div>
  )
}

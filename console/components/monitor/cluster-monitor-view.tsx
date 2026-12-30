"use client"

import * as React from "react"
import {
  ArrowsClockwiseIcon,
  BroadcastIcon,
  PauseIcon,
  PlayIcon,
  PulseIcon,
  PlusIcon,
} from "@phosphor-icons/react"

import { Meter } from "@/components/nodes/node-load"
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
  const totalServices = nodes.reduce((acc, n) => acc + n.servicesCount, 0)
  const onlineNodes = nodes.filter((n) => n.status === NODE_STATUS.ONLINE)
  const offlineNodes = nodes.filter((n) => n.status === NODE_STATUS.OFFLINE)

  if (nodes.length === 0) {
    return (
      <div className="space-y-6">
        <PageHeader
          title="Monitor"
          description="CPU, memory and services across all nodes."
        />

        <EmptyState
          icon={PulseIcon}
          title="No Connected Nodes"
          description="No node has connected to the master yet."
          actionLabel="Connect node"
          actionIcon={PlusIcon}
          onAction={() => window.location.assign("/nodes")}
        />
      </div>
    )
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title="Monitor"
        description="CPU, memory and services across all nodes."
        secondary={[
          {
            label: "Live Traffic",
            icon: BroadcastIcon,
            iconClassName: "animate-pulse text-emerald-500",
            href: "/live?from=monitor",
          },
          isStreaming
            ? {
                label: "Pause Updates",
                icon: PauseIcon,
                iconClassName: "text-amber-500",
                onClick: () => setIsStreaming(false),
              }
            : {
                label: "Resume Updates",
                icon: PlayIcon,
                iconClassName: "text-emerald-500",
                onClick: () => setIsStreaming(true),
              },
          {
            label: "Refresh",
            icon: ArrowsClockwiseIcon,
            iconClassName: isRefreshing ? "animate-spin" : undefined,
            onClick: handleRefresh,
            disabled: isRefreshing,
          },
        ]}
      />

      <div className="space-y-6">
        {/* Cluster Aggregate KPIs */}
        <div className="tk-metrics grid grid-cols-1 border border-border bg-card sm:grid-cols-2 lg:grid-cols-4">
          {/* Total Cluster CPU */}
          <div className="bg-card p-4">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span className="font-medium text-foreground">
                Cluster Compute
              </span>
            </div>
            <div className="mt-3 flex items-baseline justify-between font-mono">
              <span className="font-heading text-2xl font-bold text-foreground tabular-nums">
                {avgCpuPercent}%
              </span>
              <span className="text-xs text-muted-foreground">
                {totalCores} Total Cores
              </span>
            </div>
            <div className="mt-3">
              <Meter percent={avgCpuPercent} />
            </div>
            <div className="mt-3 flex justify-between font-mono text-xs text-muted-foreground">
              <span>Aggregated across</span>
              <span className="font-medium text-foreground">
                {nodes.length} {nodes.length === 1 ? "Node" : "Nodes"}
              </span>
            </div>
          </div>

          {/* Total Cluster Memory */}
          <div className="bg-card p-4">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span className="font-medium text-foreground">
                Cluster Memory
              </span>
            </div>
            <div className="mt-3 flex items-baseline justify-between font-mono">
              <span className="font-heading text-2xl font-bold text-foreground tabular-nums">
                {avgMemoryPercent}%
              </span>
              <span className="text-xs text-muted-foreground">
                {totalMemoryGb} GB Capacity
              </span>
            </div>
            <div className="mt-3">
              <Meter percent={avgMemoryPercent} />
            </div>
            <div className="mt-3 flex justify-between font-mono text-xs text-muted-foreground">
              <span>Total Used Approx</span>
              <span className="font-medium text-foreground">
                {((totalMemoryGb * avgMemoryPercent) / 100).toFixed(0)} GB
              </span>
            </div>
          </div>

          {/* Services */}
          <div className="bg-card p-4">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span className="font-medium text-foreground">Services</span>
            </div>
            <div className="mt-3 flex items-baseline justify-between font-mono">
              <span className="font-heading text-2xl font-bold text-foreground tabular-nums">
                {totalServices}
              </span>
              <span className="text-xs text-muted-foreground">
                across {nodes.length} {nodes.length === 1 ? "node" : "nodes"}
              </span>
            </div>
          </div>
          {/* Node health */}
          <div className="bg-card p-4">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span className="font-medium text-foreground">Nodes</span>
            </div>
            <div className="mt-3 flex items-baseline justify-between font-mono">
              <span className="font-heading text-2xl font-bold text-foreground tabular-nums">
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
            <div className="mt-3 h-1.5 w-full overflow-hidden rounded-full bg-border">
              <div
                className="h-full rounded-full bg-emerald-500"
                style={{
                  width: `${(onlineNodes.length / nodes.length) * 100}%`,
                }}
              />
            </div>
            <div className="mt-3 flex justify-between font-mono text-xs text-muted-foreground">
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

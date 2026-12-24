"use client"

import { formatBytes } from "@/lib/adapters"
import { NodeDrainBadge } from "@/components/nodes/node-drain-badge"
import { NodeIngressBadge } from "@/components/nodes/node-ingress-badge"
import * as React from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { useSystemVersion } from "@/hooks/use-settings"
import { useScrollActiveTab } from "@/hooks/use-scroll-active-tab"
import Link from "next/link"
import type { Route } from "next"
import {
  Activity,
  ArrowLeft,
  ArrowUpCircle,
  Check,
  CheckCircle2,
  ChevronDown,
  Copy,
  ExternalLink,
  FileCode2,
  HardDrive,
  LogOut,
  Layers,
  RotateCw,
  Server,
  Shield,
  Pencil,
  Trash2,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { motion } from "motion/react"
import { Flag } from "@/components/ui/flag"
import { EmptyState } from "@/components/ui/empty-state"
import { DrainNodeDialog } from "@/components/nodes/drain-node-dialog"
import { DeleteNodeDialog } from "@/components/nodes/delete-node-dialog"
import { NodeLocationDialog } from "@/components/nodes/node-location-dialog"
import {
  NodeMetricsCharts,
  TimeRangePicker,
  type TimeRange,
} from "@/components/nodes/node-metrics-charts"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { NodeTraefikConfigView } from "@/components/nodes/node-traefik-config-view"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { undrainNode } from "@/services/nodes.service"
import { usePlatformData } from "@/context/platform-data-context"
import {
  nodeKeys,
  useNode,
  useRestartNodeAgent,
  usePruneNodeDisk,
} from "@/hooks/use-nodes"
import { copyToClipboard } from "@/lib/clipboard"
import { failureMessage } from "@/lib/failure"
import { activeStatusDotClass, statusDotClass } from "@/lib/status"
import { cn } from "@/lib/utils"
import { AgentBuildBadge } from "@/components/nodes/agent-build-badge"
import { OsIcon } from "@/components/ui/os-icon"
import {
  NODE_ROLE,
  NODE_STATUS,
  USER_ROLE,
  type ServiceStatus,
} from "@/types/platform"

const STATUS_RESET_MS = 3000

export const NODE_DETAIL_TAB = {
  METRICS: "metrics",
  CONTAINERS: "containers",
  TRAEFIK: "traefik",
} as const

type TabType = (typeof NODE_DETAIL_TAB)[keyof typeof NODE_DETAIL_TAB]

interface NodeContainer {
  key: string
  serviceId: string
  projectId?: string
  name: string
  serviceName: string
  state: string
  health?: string
  serviceStatus: ServiceStatus
  restartCount: number
  startedAt?: string
}

function containerDotClass(container: NodeContainer): string {
  switch (container.state.toLowerCase()) {
    case "running":
      return "bg-emerald-500"
    case "restarting":
    case "paused":
      return "bg-amber-500"
    case "exited":
    case "dead":
      return "bg-destructive"
    default:
      return statusDotClass(container.serviceStatus)
  }
}

interface Confirmation {
  title: string
  description: string
  label: string
  run: () => Promise<void>
}

interface NodeDetailViewProps {
  nodeId: string
}

export function NodeDetailView({ nodeId }: NodeDetailViewProps) {
  const { data: nodeQuery } = useNode(nodeId)
  const { data: systemVersion } = useSystemVersion()
  const restartAgentMutation = useRestartNodeAgent()
  const pruneDiskMutation = usePruneNodeDisk()

  const { nodes, services, currentUser, updateService, deleteNode, refresh } =
    usePlatformData()
  const node = nodeQuery || nodes.find((n) => n.id === nodeId)

  const [activeTab, setActiveTab] = React.useState<TabType>("metrics")
  const tabBarRef = useScrollActiveTab<HTMLDivElement>(activeTab)
  const [copiedIp, setCopiedIp] = React.useState(false)
  const [isRestartingAgent, setIsRestartingAgent] = React.useState(false)
  const [agentRestartSuccess, setAgentRestartSuccess] = React.useState(false)
  const [isPruning, setIsPruning] = React.useState(false)
  const [pruneSuccess, setPruneSuccess] = React.useState<string | null>(null)
  const [confirm, setConfirm] = React.useState<Confirmation | null>(null)
  const [confirmOpen, setConfirmOpen] = React.useState(false)
  const ask = (confirmation: Confirmation) => {
    setConfirm(confirmation)
    setConfirmOpen(true)
  }
  const [deleteDialogOpen, setDeleteDialogOpen] = React.useState(false)
  const [range, setRange] = React.useState<TimeRange>("1h")
  const [locationDialogOpen, setLocationDialogOpen] = React.useState(false)
  const [drainDialogOpen, setDrainDialogOpen] = React.useState(false)
  const queryClient = useQueryClient()
  const refreshNodes = () => {
    queryClient.invalidateQueries({ queryKey: nodeKeys.all })
    void refresh()
  }
  const undrain = useMutation({
    mutationFn: undrainNode,
    onSuccess: refreshNodes,
  })
  const isAdmin =
    currentUser.role === USER_ROLE.ADMIN || currentUser.role === USER_ROLE.OWNER
  const [restartError, setRestartError] = React.useState<string | null>(null)
  const [actionError, setActionError] = React.useState<string | null>(null)
  const [restartingServiceId, setRestartingServiceId] = React.useState<
    string | null
  >(null)

  // Only containers the agent actually reported; a service without runtime
  // data contributes no row instead of an invented one.
  const containers: NodeContainer[] = React.useMemo(() => {
    return services
      .filter((s) => s.targetNodeId === nodeId)
      .flatMap((s) =>
        (s.containerRuntime ?? []).map((c) => ({
          key: `${s.id}:${c.name}`,
          serviceId: s.id,
          projectId: s.projectId,
          name: c.name,
          serviceName: s.name,
          state: c.state || s.containerState || s.status,
          health: c.health || s.containerHealth,
          serviceStatus: s.status,
          restartCount: c.restartCount,
          startedAt: c.startedAt,
        }))
      )
  }, [services, nodeId])

  if (!node) {
    return (
      <div className="space-y-6">
        <div className="flex items-center gap-2">
          <Link
            href="/nodes"
            className="inline-flex items-center gap-1.5 text-xs text-muted-foreground hover:text-foreground"
          >
            <ArrowLeft className="size-3.5" />
            <span>Back to Nodes</span>
          </Link>
        </div>
        <EmptyState
          icon={Server}
          title="Node Not Found"
          description="That node is not in this cluster."
          actionLabel="Return to Nodes"
          onAction={() => window.location.assign("/nodes")}
        />
      </div>
    )
  }

  const isMaster = node.role === NODE_ROLE.MASTER
  // An agent on the build of the master is only as new as the master. One that does not report its
  // build is older than that field.
  const hasUpdate =
    !node.agentBuild || node.agentBuild === "current"
      ? Boolean(systemVersion?.updateAvailable)
      : node.agentBuild !== "ahead"
  const isOnline = node.status === NODE_STATUS.ONLINE
  const memoryUsedGb = (
    (node.totalMemoryGb * node.memoryPercent) /
    100
  ).toFixed(1)

  const handleCopyIp = async (e?: React.MouseEvent) => {
    e?.stopPropagation()
    e?.preventDefault()
    if (await copyToClipboard(node.ipAddress)) {
      setCopiedIp(true)
      setTimeout(() => setCopiedIp(false), 2000)
    }
  }

  const handleRestartAgent = async () => {
    if (!node) return
    setActionError(null)
    setIsRestartingAgent(true)
    try {
      await restartAgentMutation.mutateAsync(node.id)
      setAgentRestartSuccess(true)
      setTimeout(() => setAgentRestartSuccess(false), STATUS_RESET_MS)
    } catch (err) {
      setAgentRestartSuccess(false)
      setActionError(failureMessage("update the agent", err))
    } finally {
      setIsRestartingAgent(false)
    }
  }

  const handlePruneDisk = async () => {
    if (!node) return
    setActionError(null)
    setIsPruning(true)
    try {
      const pruned = await pruneDiskMutation.mutateAsync(node.id)
      const freed = formatBytes(pruned.spaceReclaimedBytes)
      setPruneSuccess(`Freed ${freed}`)
      setTimeout(() => setPruneSuccess(null), STATUS_RESET_MS)
    } catch (err) {
      setPruneSuccess(null)
      setActionError(failureMessage("prune the Docker cache", err))
    } finally {
      setIsPruning(false)
    }
  }

  const handleRestartService = async (serviceId: string) => {
    setRestartingServiceId(serviceId)
    setRestartError(null)
    try {
      await updateService(serviceId, { action: "restart" })
    } catch (err) {
      setRestartError(failureMessage("restart the service", err))
    } finally {
      setRestartingServiceId(null)
    }
  }

  return (
    <div className="space-y-6">
      {/* Node Header Card */}
      <div className="tk-enter flex flex-col gap-5 border border-border bg-card p-5 lg:flex-row lg:items-center lg:justify-between">
        <div className="flex items-start gap-4">
          <Flag
            src={node.location.flag}
            alt={node.location.name}
            width={44}
            height={29}
            className="h-8"
          />

          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2.5">
              <h1 className="text-xl leading-7 font-bold text-foreground">
                {node.name}
              </h1>

              <span
                className={cn(
                  "px-2 py-0.5 tk-label",
                  node.role === NODE_ROLE.MASTER
                    ? "border border-border bg-muted text-primary"
                    : "bg-muted text-muted-foreground"
                )}
              >
                {node.role}
              </span>
              <NodeIngressBadge status={node.ingressStatus} />
              <NodeDrainBadge node={node} />

              <div className="inline-flex items-center gap-1.5 border border-border bg-muted/40 px-2.5 py-0.5 font-mono text-xs">
                <span
                  className={cn("size-2", activeStatusDotClass(isOnline))}
                />
                <span className="capitalize">{node.status}</span>
              </div>
            </div>

            <div className="tk-dotted mt-1.5 gap-y-1 text-xs text-muted-foreground">
              {isAdmin ? (
                <button
                  type="button"
                  onClick={() => setLocationDialogOpen(true)}
                  className="inline-flex items-center gap-1.5 hover:text-foreground hover:underline"
                  title="Edit label and location"
                  aria-label={`Edit label and location: ${node.location.city || node.location.name}`}
                >
                  <span>{node.location.city || node.location.name}</span>
                  <Pencil className="size-3" />
                </button>
              ) : (
                <span>{node.location.city || node.location.name}</span>
              )}
              <div className="flex items-center gap-1 font-mono">
                <span>IP:</span>
                <span className="text-foreground">{node.ipAddress}</span>
                <Button
                  type="button"
                  size="icon-xs"
                  variant="ghost"
                  onClick={handleCopyIp}
                  className="size-5 text-muted-foreground hover:text-foreground"
                  title={copiedIp ? "Copied IP address" : "Copy IP address"}
                  aria-label={
                    copiedIp ? "Copied IP address" : "Copy IP address"
                  }
                >
                  {copiedIp ? (
                    <Check className="size-3 text-emerald-500" />
                  ) : (
                    <Copy className="size-3" />
                  )}
                </Button>
              </div>
              <span className="inline-flex items-center gap-1.5 font-mono">
                <OsIcon os={node.os} className="size-3.5" />
                {node.os}
              </span>
              <span className="font-mono">Uptime: {node.uptime}</span>
            </div>
          </div>
        </div>

        {/* Quick Operations */}
        <div className="flex shrink-0 flex-wrap items-center gap-2">
          {(pruneSuccess || agentRestartSuccess) && (
            <span className="inline-flex items-center gap-1 border border-emerald-500/20 bg-emerald-500/10 px-2 py-1 font-mono text-xs text-emerald-500">
              <CheckCircle2 className="size-3" />
              <span>{pruneSuccess ?? "Update started"}</span>
            </span>
          )}

          {isAdmin && (
            <Button
              size="md"
              variant="outline"
              disabled={isPruning || !node.agentConnected}
              onClick={() =>
                ask({
                  title: `Prune the Docker cache on ${node.name}?`,
                  description:
                    "Removes untagged images, and the build cache if the cleanup settings include it. Containers, volumes and tagged images stay.",
                  label: "Prune",
                  run: handlePruneDisk,
                })
              }
            >
              {isPruning ? (
                <RotateCw className="size-3.5 animate-spin" />
              ) : (
                <HardDrive className="size-3.5" />
              )}
              <span>{isPruning ? "Pruning..." : "Prune Docker Cache"}</span>
            </Button>
          )}

          {isAdmin && (
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <Button size="md" variant="outline">
                    <span>Actions</span>
                    <ChevronDown className="size-3 text-muted-foreground" />
                  </Button>
                }
              />
              <DropdownMenuContent align="end" className="w-44">
                {!node.draining && (
                  <DropdownMenuItem
                    onClick={() => setDrainDialogOpen(true)}
                    className="gap-2 text-xs"
                  >
                    <LogOut className="size-3.5 text-muted-foreground" />
                    <span>Drain node</span>
                  </DropdownMenuItem>
                )}
                <DropdownMenuItem
                  disabled={
                    !hasUpdate ||
                    isRestartingAgent ||
                    agentRestartSuccess ||
                    !node.agentConnected
                  }
                  onClick={() =>
                    ask({
                      title: `Update ${node.name}?`,
                      description: `Installs the newest Tako on this node${isMaster ? " and restarts the console" : ""}. If a check fails, the previous version is put back.`,
                      label: "Update",
                      run: handleRestartAgent,
                    })
                  }
                  className="gap-2 text-xs"
                >
                  <ArrowUpCircle className="size-3.5 text-muted-foreground" />
                  <span>Update agent</span>
                </DropdownMenuItem>
                {!isMaster && (
                  <>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      onClick={() => setDeleteDialogOpen(true)}
                      className="gap-2 text-xs text-destructive focus:bg-destructive/10 focus:text-destructive data-highlighted:bg-destructive/10 data-highlighted:text-destructive"
                    >
                      <Trash2 className="size-3.5" />
                      <span>Remove Node</span>
                    </DropdownMenuItem>
                  </>
                )}
              </DropdownMenuContent>
            </DropdownMenu>
          )}
        </div>
      </div>

      {actionError && (
        <p role="alert" className="text-xs text-destructive">
          {actionError}
        </p>
      )}

      {node.draining && (
        <div className="flex flex-col gap-3 border border-border bg-card px-5 py-3 text-xs sm:flex-row sm:items-center sm:justify-between">
          <p className="text-foreground">
            {node.drained
              ? isMaster
                ? "No services are left here. Switching the master off still stops the console and all deploys."
                : "This node is empty. It can be switched off or removed."
              : node.servicesCount > 0
                ? `Draining. ${node.servicesCount} ${node.servicesCount === 1 ? "service is" : "services are"} still here.`
                : "Draining. The last containers are being removed."}
          </p>
          {isAdmin && (
            <div className="flex flex-wrap gap-2">
              {node.servicesCount > 0 && (
                <Button
                  size="sm"
                  className="text-xs"
                  onClick={() => setDrainDialogOpen(true)}
                >
                  Move services
                </Button>
              )}
              <Button
                size="sm"
                variant="outline"
                className="text-xs"
                disabled={undrain.isPending}
                onClick={() => undrain.mutate(node.id)}
              >
                Stop draining
              </Button>
            </div>
          )}
          {undrain.error && (
            <p role="alert" className="text-destructive">
              {undrain.error.message}
            </p>
          )}
        </div>
      )}

      {/* Metrics & Gauges Cards Grid */}
      <div className="grid grid-cols-1 gap-px overflow-hidden border border-border bg-border sm:grid-cols-2 lg:grid-cols-4">
        {/* CPU Gauge */}
        <div className="bg-card p-4">
          <div className="flex items-center justify-between text-xs text-muted-foreground">
            <span className="font-medium text-foreground">CPU Utilization</span>
          </div>
          <div className="mt-3 flex items-baseline justify-between font-mono">
            <span className="font-heading text-2xl font-bold text-foreground tabular-nums">
              {node.cpuPercent}%
            </span>
            <span className="text-xs text-muted-foreground">
              {node.totalCores} vCPUs
            </span>
          </div>
          <div className="mt-3 h-2 w-full overflow-hidden bg-muted dark:bg-border">
            <div
              className={cn(
                "h-full transition-all duration-240",
                node.cpuPercent > 80
                  ? "bg-destructive"
                  : node.cpuPercent > 60
                    ? "bg-amber-500"
                    : "bg-muted-foreground"
              )}
              style={{ width: `${node.cpuPercent}%` }}
            />
          </div>
        </div>

        {/* Memory Gauge */}
        <div className="bg-card p-4">
          <div className="flex items-center justify-between text-xs text-muted-foreground">
            <span className="font-medium text-foreground">Memory Usage</span>
          </div>
          <div className="mt-3 flex items-baseline justify-between font-mono">
            <span className="font-heading text-2xl font-bold text-foreground tabular-nums">
              {node.memoryPercent}%
            </span>
            <span className="text-xs text-muted-foreground">
              {memoryUsedGb} / {node.totalMemoryGb} GB
            </span>
          </div>
          <div className="mt-3 h-2 w-full overflow-hidden bg-muted dark:bg-border">
            <div
              className={cn(
                "h-full transition-all duration-240",
                node.memoryPercent > 80
                  ? "bg-destructive"
                  : node.memoryPercent > 60
                    ? "bg-amber-500"
                    : "bg-muted-foreground"
              )}
              style={{ width: `${node.memoryPercent}%` }}
            />
          </div>
          <div className="mt-3 flex justify-between font-mono text-xs text-muted-foreground">
            <span>Available Free</span>
            <span className="font-medium text-foreground">
              {(node.totalMemoryGb - parseFloat(memoryUsedGb)).toFixed(1)} GB
            </span>
          </div>
        </div>

        {/* Disk Gauge */}
        <div className="bg-card p-4">
          <div className="flex items-center justify-between text-xs text-muted-foreground">
            <span className="font-medium text-foreground">Disk Allocation</span>
            <HardDrive className="size-4 text-muted-foreground" />
          </div>
          <div className="mt-3 flex items-baseline justify-between font-mono">
            <span className="font-heading text-2xl font-bold text-foreground tabular-nums">
              {node.diskPercent}%
            </span>
            <span className="text-xs text-muted-foreground">
              {node.diskTotalGb} GB
            </span>
          </div>
          <div className="mt-3 h-2 w-full overflow-hidden bg-muted dark:bg-border">
            <div
              className="h-full bg-muted-foreground/60 transition-all duration-240"
              style={{ width: `${node.diskPercent}%` }}
            />
          </div>
          {node.diskPercent > 0 && (
            <div className="mt-3 flex justify-between font-mono text-xs text-muted-foreground">
              <span>Available Free</span>
              <span className="font-medium text-foreground">
                {(node.diskTotalGb * (1 - node.diskPercent / 100)).toFixed(1)}{" "}
                GB
              </span>
            </div>
          )}
        </div>

        {/* gRPC & Docker Engine */}
        <div className="bg-card p-4">
          <div className="flex items-center justify-between text-xs text-muted-foreground">
            <span className="font-medium text-foreground">Agent & Engine</span>
            <Shield className="size-4 text-primary" />
          </div>
          <div className="mt-2 space-y-1.5 font-mono text-xs">
            <div className="flex items-center justify-between">
              <span className="text-muted-foreground">Docker Engine:</span>
              <span className="font-semibold text-foreground">
                {node.dockerVersion}
              </span>
            </div>
            {node.agentVersion && (
              <div className="flex items-center justify-between gap-2">
                <span className="text-muted-foreground">Agent:</span>
                <span className="flex min-w-0 items-center gap-1.5">
                  <span className="truncate font-semibold text-foreground">
                    {node.agentVersion}
                  </span>
                  <AgentBuildBadge build={node.agentBuild} />
                </span>
              </div>
            )}
            {node.kernelVersion && (
              <div className="flex items-center justify-between gap-2">
                <span className="text-muted-foreground">Kernel:</span>
                <span className="truncate text-foreground">
                  {node.kernelVersion}
                </span>
              </div>
            )}
            <div className="flex items-center justify-between">
              <span className="text-muted-foreground">Last Heartbeat:</span>
              <span className="text-foreground">{node.lastHeartbeat}</span>
            </div>
            {node.networkRxKbps !== undefined &&
              node.networkTxKbps !== undefined && (
                <div className="flex items-center justify-between">
                  <span className="text-muted-foreground">Network:</span>
                  <span className="text-foreground tabular-nums">
                    rx {node.networkRxKbps.toFixed(1)} · tx{" "}
                    {node.networkTxKbps.toFixed(1)} kB/s
                  </span>
                </div>
              )}
          </div>
        </div>
      </div>

      {/* Tabs Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-x-4 border-b border-border">
        <div
          ref={tabBarRef}
          className="flex [scrollbar-width:none] items-center gap-1 overflow-x-auto [&::-webkit-scrollbar]:hidden"
        >
          <button
            type="button"
            onClick={() => setActiveTab(NODE_DETAIL_TAB.METRICS)}
            className={cn(
              "relative flex shrink-0 items-center gap-2 px-4 py-2.5 text-xs font-medium whitespace-nowrap transition-colors",
              activeTab === NODE_DETAIL_TAB.METRICS
                ? "font-semibold text-foreground"
                : "text-muted-foreground hover:text-foreground"
            )}
          >
            {activeTab === NODE_DETAIL_TAB.METRICS && (
              <motion.div
                layoutId="node-detail-tab-indicator"
                className="absolute right-0 bottom-0 left-0 h-0.5 bg-primary"
                transition={{ duration: 0.18, ease: [0.2, 0, 0, 1] }}
              />
            )}
            <Activity className="size-3.5" />
            <span>System Metrics</span>
          </button>

          <button
            type="button"
            onClick={() => setActiveTab(NODE_DETAIL_TAB.CONTAINERS)}
            className={cn(
              "relative flex shrink-0 items-center gap-2 px-4 py-2.5 text-xs font-medium whitespace-nowrap transition-colors",
              activeTab === NODE_DETAIL_TAB.CONTAINERS
                ? "font-semibold text-foreground"
                : "text-muted-foreground hover:text-foreground"
            )}
          >
            {activeTab === NODE_DETAIL_TAB.CONTAINERS && (
              <motion.div
                layoutId="node-detail-tab-indicator"
                className="absolute right-0 bottom-0 left-0 h-0.5 bg-primary"
                transition={{ duration: 0.18, ease: [0.2, 0, 0, 1] }}
              />
            )}
            <Layers className="size-3.5" />
            <span>Containers</span>
            <span className="py-0.2 bg-muted px-1.5 font-mono text-xs">
              {containers.length}
            </span>
          </button>

          <button
            type="button"
            onClick={() => setActiveTab(NODE_DETAIL_TAB.TRAEFIK)}
            className={cn(
              "relative flex shrink-0 items-center gap-2 px-4 py-2.5 text-xs font-medium whitespace-nowrap transition-colors",
              activeTab === NODE_DETAIL_TAB.TRAEFIK
                ? "font-semibold text-foreground"
                : "text-muted-foreground hover:text-foreground"
            )}
          >
            {activeTab === NODE_DETAIL_TAB.TRAEFIK && (
              <motion.div
                layoutId="node-detail-tab-indicator"
                className="absolute right-0 bottom-0 left-0 h-0.5 bg-primary"
                transition={{ duration: 0.18, ease: [0.2, 0, 0, 1] }}
              />
            )}
            <FileCode2 className="size-3.5" />
            <span>Traefik Config</span>
          </button>
        </div>
        {activeTab === NODE_DETAIL_TAB.METRICS && (
          <TimeRangePicker value={range} onChange={setRange} />
        )}
      </div>

      {/* Tab Panels */}
      <motion.div
        key={activeTab}
        initial={{ opacity: 0, y: 4 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.18, ease: [0.2, 0, 0, 1] }}
      >
        {activeTab === NODE_DETAIL_TAB.METRICS && (
          <NodeMetricsCharts node={node} range={range} />
        )}

        {activeTab === NODE_DETAIL_TAB.CONTAINERS && (
          <div className="space-y-4">
            {restartError && (
              <p role="alert" className="text-xs text-destructive">
                {restartError}
              </p>
            )}
            {containers.length === 0 ? (
              <div className="border border-dashed border-border p-8 text-center">
                <Layers className="mx-auto size-8 text-muted-foreground/60" />
                <h3 className="mt-2 text-sm font-semibold text-foreground">
                  No Container Runtime Reported on this Node
                </h3>
                <p className="mt-1 text-xs text-muted-foreground">
                  Containers appear here once the agent reports runtime data for
                  services on this node.
                </p>
                <div className="mt-4">
                  <Button
                    size="sm"
                    nativeButton={false}
                    render={<Link href="/projects" />}
                  >
                    Go to Projects
                  </Button>
                </div>
              </div>
            ) : (
              <div className="tk-enter overflow-x-auto border border-border bg-card">
                <table className="w-full text-left text-xs">
                  <thead className="border-b border-border tk-label text-muted-foreground">
                    <tr>
                      <th className="px-4 py-3">Container</th>
                      <th className="px-4 py-3">Service</th>
                      <th className="px-4 py-3">Status</th>
                      <th className="px-4 py-3">Restarts</th>
                      <th className="px-4 py-3">Started</th>
                      <th className="px-4 py-3 text-right">Actions</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-border">
                    {containers.map((c) => {
                      const isRestarting = restartingServiceId === c.serviceId
                      const detailHref: Route | undefined = c.projectId
                        ? (`/projects/${c.projectId}/services/${c.serviceId}` as Route)
                        : undefined

                      return (
                        <tr
                          key={c.key}
                          className="transition-colors hover:bg-muted/20"
                        >
                          <td className="px-4 py-3 font-mono font-medium text-foreground">
                            {detailHref ? (
                              <Link
                                href={detailHref}
                                className="transition-colors hover:text-primary hover:underline"
                              >
                                {c.name}
                              </Link>
                            ) : (
                              c.name
                            )}
                          </td>
                          <td className="px-4 py-3">
                            {detailHref ? (
                              <Link
                                href={detailHref}
                                className="inline-block bg-muted px-2 py-0.5 font-mono text-xs text-foreground transition-colors hover:bg-muted/80 hover:text-primary hover:underline"
                              >
                                {c.serviceName}
                              </Link>
                            ) : (
                              <span className="bg-muted px-2 py-0.5 font-mono text-xs">
                                {c.serviceName}
                              </span>
                            )}
                          </td>
                          <td
                            className="px-4 py-3"
                            aria-label={`Status ${c.state}`}
                          >
                            <span className="inline-flex items-center gap-1.5 border border-border bg-muted/40 px-2 py-0.5 font-mono text-xs">
                              <span
                                className={cn("size-1.5", containerDotClass(c))}
                              />
                              <span>
                                {c.state}
                                {c.health ? ` · ${c.health}` : ""}
                              </span>
                            </span>
                          </td>
                          <td className="px-4 py-3 font-mono text-foreground">
                            {c.restartCount}
                          </td>
                          <td className="px-4 py-3 font-mono text-muted-foreground">
                            {c.startedAt
                              ? new Date(c.startedAt).toLocaleString()
                              : "—"}
                          </td>
                          <td className="px-4 py-3 text-right">
                            <div className="flex items-center justify-end gap-1">
                              {detailHref && (
                                <Button
                                  size="icon-xs"
                                  variant="ghost"
                                  nativeButton={false}
                                  render={<Link href={detailHref} />}
                                  className="size-7 text-muted-foreground hover:text-foreground"
                                  title="View service details"
                                  aria-label="View service details"
                                >
                                  <ExternalLink className="size-3.5" />
                                </Button>
                              )}
                              <Button
                                size="icon-xs"
                                variant="ghost"
                                onClick={() =>
                                  ask({
                                    title: `Restart ${c.serviceName}?`,
                                    description:
                                      "It may not answer until it is running again.",
                                    label: "Restart",
                                    run: () =>
                                      handleRestartService(c.serviceId),
                                  })
                                }
                                disabled={isRestarting}
                                className="size-7 text-muted-foreground hover:text-foreground"
                                title="Restart service"
                                aria-label="Restart service"
                              >
                                <RotateCw
                                  className={cn(
                                    "size-3.5",
                                    isRestarting && "animate-spin text-primary"
                                  )}
                                />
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
          </div>
        )}

        {/* Tab 3: Traefik Ingress & Configuration Manager */}
        {activeTab === NODE_DETAIL_TAB.TRAEFIK && (
          <NodeTraefikConfigView node={node} />
        )}
      </motion.div>

      <Dialog open={confirmOpen} onOpenChange={setConfirmOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{confirm?.title}</DialogTitle>
            <DialogDescription>{confirm?.description}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => setConfirmOpen(false)}
            >
              Cancel
            </Button>
            <Button
              type="button"
              onClick={() => {
                setConfirmOpen(false)
                void confirm?.run()
              }}
            >
              {confirm?.label}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <NodeLocationDialog
        node={node}
        open={locationDialogOpen}
        onOpenChange={setLocationDialogOpen}
      />

      <DrainNodeDialog
        node={node}
        nodes={nodes}
        open={drainDialogOpen}
        onOpenChange={setDrainDialogOpen}
        onDrained={refreshNodes}
      />

      <DeleteNodeDialog
        node={node}
        open={deleteDialogOpen}
        onOpenChange={setDeleteDialogOpen}
        onConfirm={async (id, options) => {
          await deleteNode(id, options)
          window.location.assign("/nodes")
        }}
      />
    </div>
  )
}

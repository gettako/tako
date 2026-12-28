"use client"

import { formatBytes } from "@/lib/adapters"
import { NodeDrainBadge } from "@/components/nodes/node-drain-badge"
import { NodeIngressBadge } from "@/components/nodes/node-ingress-badge"
import * as React from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { useSystemVersion } from "@/hooks/use-settings"
import { TabBar } from "@/components/ui/tab-bar"
import Link from "next/link"
import type { Route } from "next"
import {
  ArrowCircleUpIcon,
  ArrowClockwiseIcon,
  ArrowLeftIcon,
  ArrowSquareOutIcon,
  CaretDownIcon,
  CheckCircleIcon,
  CheckIcon,
  CopyIcon,
  FileCodeIcon,
  FileTextIcon,
  GaugeIcon,
  HardDriveIcon,
  HardDrivesIcon,
  PencilSimpleIcon,
  PlugsIcon,
  PulseIcon,
  ShieldIcon,
  SignOutIcon,
  StackIcon,
  TrashIcon,
} from "@phosphor-icons/react"

import { Meter } from "@/components/nodes/node-load"
import { Button } from "@/components/ui/button"
import { motion } from "motion/react"
import { Flag } from "@/components/ui/flag"
import { EmptyState } from "@/components/ui/empty-state"
import { DrainNodeDialog } from "@/components/nodes/drain-node-dialog"
import { AddNodeDialog } from "@/components/nodes/add-node-dialog"
import { DeleteNodeDialog } from "@/components/nodes/delete-node-dialog"
import { NodeLocationDialog } from "@/components/nodes/node-location-dialog"
import { DeployLimitsDialog } from "@/components/nodes/deploy-limits-dialog"
import { NodeReportDialog } from "@/components/nodes/node-report-dialog"
import { RenameNodeDialog } from "@/components/nodes/rename-node-dialog"
import {
  NodeMetricsCharts,
  TimeRangePicker,
  type TimeRange,
} from "@/components/nodes/node-metrics-charts"
import { NodeFuguTab } from "@/components/nodes/node-fugu-tab"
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
import { useUrlParam } from "@/hooks/use-url-param"
import { copyToClipboard } from "@/lib/clipboard"
import { failureMessage } from "@/lib/failure"
import { activeStatusDotClass, statusDotClass } from "@/lib/status"
import { confirmAction, type ConfirmOptions } from "@/lib/confirm"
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
  FUGU: "fugu",
} as const

const TAB_IDS = Object.values(NODE_DETAIL_TAB)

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

interface Confirmation extends ConfirmOptions {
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

  const [activeTab, setActiveTab] = useUrlParam("tab", TAB_IDS)
  const [copiedIp, setCopiedIp] = React.useState(false)
  const [isRestartingAgent, setIsRestartingAgent] = React.useState(false)
  const [agentRestartSuccess, setAgentRestartSuccess] = React.useState(false)
  const [isPruning, setIsPruning] = React.useState(false)
  const [pruneSuccess, setPruneSuccess] = React.useState<string | null>(null)
  const ask = async ({ run, ...options }: Confirmation) => {
    if (await confirmAction(options)) await run()
  }
  const [deleteDialogOpen, setDeleteDialogOpen] = React.useState(false)
  const [enrollDialogOpen, setEnrollDialogOpen] = React.useState(false)
  const [range, setRange] = React.useState<TimeRange>("1h")
  const [locationDialogOpen, setLocationDialogOpen] = React.useState(false)
  const [renameDialogOpen, setRenameDialogOpen] = React.useState(false)
  const [reportDialogOpen, setReportDialogOpen] = React.useState(false)
  const [limitsDialogOpen, setLimitsDialogOpen] = React.useState(false)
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
            <ArrowLeftIcon className="size-3.5" />
            <span>Back to Nodes</span>
          </Link>
        </div>
        <EmptyState
          icon={HardDrivesIcon}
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
              {node.hostname && node.hostname !== node.name && (
                <span className="font-mono" title="Hostname">
                  {node.hostname}
                </span>
              )}
              {isAdmin ? (
                <button
                  type="button"
                  onClick={() => setLocationDialogOpen(true)}
                  className="tk-hit inline-flex items-center gap-1.5 hover:text-foreground hover:underline"
                  title="Edit label and location"
                  aria-label={`Edit label and location: ${node.location.city || node.location.name}`}
                >
                  <span>{node.location.city || node.location.name}</span>
                  <PencilSimpleIcon className="size-3" />
                </button>
              ) : (
                <span>{node.location.city || node.location.name}</span>
              )}
              <div className="flex items-center gap-1 font-mono">
                <span>IP:</span>
                <span className="text-foreground">{node.ipAddress}</span>
                <Button
                  type="button"
                  size="icon-sm"
                  variant="ghost"
                  onClick={handleCopyIp}
                  className="-my-2 text-muted-foreground hover:text-foreground"
                  title={copiedIp ? "Copied IP address" : "Copy IP address"}
                  aria-label={
                    copiedIp ? "Copied IP address" : "Copy IP address"
                  }
                >
                  {copiedIp ? (
                    <CheckIcon className="size-3.5 text-emerald-500" />
                  ) : (
                    <CopyIcon className="size-3.5" />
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
              <CheckCircleIcon className="size-3" />
              <span>{pruneSuccess ?? "Update started"}</span>
            </span>
          )}

          {isAdmin && (
            <Button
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
                <ArrowClockwiseIcon className="size-3.5 animate-spin" />
              ) : (
                <HardDriveIcon className="size-3.5" />
              )}
              <span>{isPruning ? "Pruning..." : "Prune Docker Cache"}</span>
            </Button>
          )}

          {isAdmin && (
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <Button variant="outline">
                    <span>Actions</span>
                    <CaretDownIcon className="size-3.5 text-muted-foreground" />
                  </Button>
                }
              />
              <DropdownMenuContent align="end" className="w-44">
                <DropdownMenuItem
                  onClick={() => setRenameDialogOpen(true)}
                  className="gap-2 text-xs"
                >
                  <PencilSimpleIcon className="size-3.5 text-muted-foreground" />
                  <span>Rename</span>
                </DropdownMenuItem>
                <DropdownMenuItem
                  onClick={() => setLimitsDialogOpen(true)}
                  className="gap-2 text-xs"
                >
                  <GaugeIcon className="size-3.5 text-muted-foreground" />
                  <span>Deploy limits</span>
                </DropdownMenuItem>
                <DropdownMenuItem
                  onClick={() => setReportDialogOpen(true)}
                  className="gap-2 text-xs"
                >
                  <FileTextIcon className="size-3.5 text-muted-foreground" />
                  <span>Diagnostics</span>
                </DropdownMenuItem>
                {!node.draining && (
                  <DropdownMenuItem
                    onClick={() => setDrainDialogOpen(true)}
                    className="gap-2 text-xs"
                  >
                    <SignOutIcon className="size-3.5 text-muted-foreground" />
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
                  <ArrowCircleUpIcon className="size-3.5 text-muted-foreground" />
                  <span>Update agent</span>
                </DropdownMenuItem>
                {!isMaster && !isOnline && (
                  <DropdownMenuItem
                    onClick={() => setEnrollDialogOpen(true)}
                    className="gap-2 text-xs"
                  >
                    <PlugsIcon className="size-3.5 text-muted-foreground" />
                    <span>Enroll again</span>
                  </DropdownMenuItem>
                )}
                {!isMaster && (
                  <>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      onClick={() => setDeleteDialogOpen(true)}
                      className="gap-2 text-xs text-destructive focus:bg-destructive/10 focus:text-destructive data-highlighted:bg-destructive/10 data-highlighted:text-destructive"
                    >
                      <TrashIcon className="size-3.5" />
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

                  onClick={() => setDrainDialogOpen(true)}
                >
                  Move services
                </Button>
              )}
              <Button
                size="sm"
                variant="outline"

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
      <div className="tk-metrics grid grid-cols-1 border border-border bg-card sm:grid-cols-2 lg:grid-cols-4">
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
          <div className="mt-3">
            <Meter percent={node.cpuPercent} />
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
          <div className="mt-3">
            <Meter percent={node.memoryPercent} />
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
            <HardDriveIcon className="size-4 text-muted-foreground" />
          </div>
          <div className="mt-3 flex items-baseline justify-between font-mono">
            <span className="font-heading text-2xl font-bold text-foreground tabular-nums">
              {node.diskPercent}%
            </span>
            <span className="text-xs text-muted-foreground">
              {node.diskTotalGb} GB
            </span>
          </div>
          <div className="mt-3">
            <Meter percent={node.diskPercent} />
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
            <ShieldIcon className="size-4 text-primary" />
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
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-3">
        <TabBar
          label="Node sections"
          value={activeTab}
          onChange={setActiveTab}
          tabs={[
            { id: NODE_DETAIL_TAB.METRICS, label: "System Metrics" },
            {
              id: NODE_DETAIL_TAB.CONTAINERS,
              label: "Containers",
              extra: (
                <span className="bg-muted px-1.5 py-0.5 font-mono text-xs">
                  {containers.length}
                </span>
              ),
            },
            { id: NODE_DETAIL_TAB.TRAEFIK, label: "Traefik Config" },
            { id: NODE_DETAIL_TAB.FUGU, label: "Fugu" },
          ]}
        />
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
              <div className="border border-border bg-card p-8 text-center">
                <StackIcon
                  weight="duotone"
                  className="mx-auto size-8 text-muted-foreground/60"
                />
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
                      <th className="hidden px-4 py-3 sm:table-cell">
                        Service
                      </th>
                      <th className="px-4 py-3">Status</th>
                      <th className="hidden px-4 py-3 md:table-cell">
                        Restarts
                      </th>
                      <th className="hidden px-4 py-3 lg:table-cell">
                        Started
                      </th>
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
                          <td className="hidden px-4 py-3 sm:table-cell">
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
                          <td className="hidden px-4 py-3 font-mono text-foreground md:table-cell">
                            {c.restartCount}
                          </td>
                          <td className="hidden px-4 py-3 font-mono text-muted-foreground lg:table-cell">
                            {c.startedAt
                              ? new Date(c.startedAt).toLocaleString()
                              : "—"}
                          </td>
                          <td className="px-4 py-3 text-right">
                            <div className="flex items-center justify-end gap-1">
                              {detailHref && (
                                <Button
                                  size="icon-sm"
                                  variant="ghost"
                                  nativeButton={false}
                                  render={<Link href={detailHref} />}
                                  className="text-muted-foreground hover:text-foreground"
                                  title="View service details"
                                  aria-label="View service details"
                                >
                                  <ArrowSquareOutIcon className="size-3.5" />
                                </Button>
                              )}
                              <Button
                                size="icon-sm"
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
                                className="text-muted-foreground hover:text-foreground"
                                title="Restart service"
                                aria-label="Restart service"
                              >
                                <ArrowClockwiseIcon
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

        {activeTab === NODE_DETAIL_TAB.FUGU && <NodeFuguTab node={node} />}
      </motion.div>

      <RenameNodeDialog
        node={node}
        open={renameDialogOpen}
        onOpenChange={setRenameDialogOpen}
      />
      <NodeReportDialog
        node={node}
        open={reportDialogOpen}
        onOpenChange={setReportDialogOpen}
      />
      <DeployLimitsDialog
        node={node}
        open={limitsDialogOpen}
        onOpenChange={setLimitsDialogOpen}
      />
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

      <AddNodeDialog
        node={node}
        open={enrollDialogOpen}
        onOpenChange={setEnrollDialogOpen}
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

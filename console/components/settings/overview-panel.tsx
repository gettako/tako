"use client"

import * as React from "react"
import {
  Archive,
  ArrowRight,
  ArrowUpCircle,
  Bell,
  Boxes,
  CheckCircle2,
  Clock,
  FolderGit2,
  Globe,
  HardDrive,
  Info,
  Loader2,
  Radio,
  RefreshCw,
  Server,
  ShieldCheck,
  Sliders,
  Users,
} from "lucide-react"

import {
  ApiError,
  DEFAULT_PORTS,
  type ApiChannel,
  type ApiChannelInfo,
  type ApiOtaRun,
} from "@/lib/api"
import { OtaProgress } from "@/components/settings/ota-progress"
import { channelMove, channelMoveBlocked, isOtaRunning } from "@/lib/ota"
import {
  getChannelInfo,
  getOtaRun,
  startOta,
  switchChannel,
} from "@/services/settings.service"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import type { SettingsSection } from "@/components/settings/settings-nav"
import { NODE_ROLE, NODE_STATUS, SERVICE_STATUS } from "@/types/platform"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { usePlatformData } from "@/context/platform-data-context"
import { resolveClusterDnsTargetIp } from "@/lib/domain"
import { cn } from "@/lib/utils"

interface OverviewPanelProps {
  onNavigateToTab?: (tab: SettingsSection) => void
}

export function OverviewPanel({ onNavigateToTab }: OverviewPanelProps) {
  const {
    nodes,
    services,
    settings,
    snapshots,
    domainConfig,
    users,
    invites,
    registries,
    gitProviders,
    syncedRepos,
    systemVersion,
    checkSystemVersion,
    updateSystem,
  } = usePlatformData()

  const [updateModalOpen, setUpdateModalOpen] = React.useState(false)
  const [isCheckingUpdate, setIsCheckingUpdate] = React.useState(false)
  const [isUpdating, setIsUpdating] = React.useState(false)
  const [updateDone, setUpdateDone] = React.useState(false)
  const [otaRun, setOtaRun] = React.useState<ApiOtaRun | null>(null)
  const [otaReconnecting, setOtaReconnecting] = React.useState(false)
  const [otaError, setOtaError] = React.useState("")
  const [otaNodeIds, setOtaNodeIds] = React.useState<string[]>([])
  const [updateTarget, setUpdateTarget] = React.useState<"all" | "traefik">(
    "all"
  )
  const [channelInfo, setChannelInfo] = React.useState<ApiChannelInfo | null>(
    null
  )
  const [pickedChannel, setPickedChannel] = React.useState<ApiChannel | null>(
    null
  )
  const [confirmSwitch, setConfirmSwitch] = React.useState(false)

  // Real Computed Cluster Metrics
  const onlineNodes = nodes.filter((n) => n.status === NODE_STATUS.ONLINE)
  const masterNode =
    nodes.find(
      (n) => n.role === NODE_ROLE.MASTER && n.status === NODE_STATUS.ONLINE
    ) ||
    nodes.find((n) => n.role === NODE_ROLE.MASTER) ||
    onlineNodes[0] ||
    nodes[0]
  const masterIp = resolveClusterDnsTargetIp(nodes) || "Unavailable"
  const runningServices = services.filter(
    (s) =>
      s.status === SERVICE_STATUS.RUNNING ||
      s.status === SERVICE_STATUS.DEPLOYING
  )
  const isClusterHealthy =
    nodes.length > 0 && onlineNodes.length === nodes.length

  const s3Buckets = settings.s3Buckets || []
  const defaultBucket = s3Buckets.find((b) => b.isDefault) || s3Buckets[0]

  // Active notification channels
  const activeChannels: string[] = []
  if (settings.webhookUrl) activeChannels.push("Discord")
  if (settings.slackWebhookUrl) activeChannels.push("Slack")
  if (settings.emailAlertsEnabled) activeChannels.push("Email")
  if (settings.telegramEnabled) activeChannels.push("Telegram")

  const handleCheckUpdate = async () => {
    setIsCheckingUpdate(true)
    try {
      await checkSystemVersion()
    } finally {
      setIsCheckingUpdate(false)
    }
  }

  // Show the latest run when the dialog opens, and follow it while it runs. The control plane
  // restarts during the master's step, so a failed poll then is expected, not an error.
  const followingOta = updateModalOpen && isOtaRunning(otaRun)
  React.useEffect(() => {
    if (!updateModalOpen) return
    let cancelled = false
    const poll = async () => {
      try {
        const run = await getOtaRun()
        if (cancelled) return
        setOtaRun(run)
        setOtaReconnecting(false)
      } catch {
        if (!cancelled) setOtaReconnecting(true)
      }
    }
    void poll()
    const timer = followingOta
      ? setInterval(() => void poll(), 3000)
      : undefined
    return () => {
      cancelled = true
      if (timer) clearInterval(timer)
    }
  }, [updateModalOpen, followingOta])

  // The channel options are read when the dialog opens: each says whether the cluster may move.
  React.useEffect(() => {
    if (!updateModalOpen) return
    let cancelled = false
    getChannelInfo()
      .then((info) => !cancelled && setChannelInfo(info))
      .catch(() => !cancelled && setChannelInfo(null))
    return () => {
      cancelled = true
      setPickedChannel(null)
      setConfirmSwitch(false)
    }
  }, [updateModalOpen])

  const switchOption = channelMove(channelInfo, pickedChannel)
  const switchBlocked = channelMoveBlocked(switchOption, confirmSwitch)

  const handleStartOta = async () => {
    setIsUpdating(true)
    setOtaError("")
    try {
      setOtaRun(
        switchOption
          ? await switchChannel(switchOption.channel, confirmSwitch)
          : await startOta(otaNodeIds)
      )
    } catch (error) {
      setOtaError(
        error instanceof ApiError
          ? error.message
          : "Could not start the update."
      )
    } finally {
      setIsUpdating(false)
    }
  }

  const handleStartUpdate = async () => {
    if (updateTarget === "all") return handleStartOta()
    setIsUpdating(true)
    try {
      await updateSystem(updateTarget)
      setUpdateDone(true)
      setTimeout(() => {
        setUpdateModalOpen(false)
        setUpdateDone(false)
      }, 2000)
    } catch {
      //
    } finally {
      setIsUpdating(false)
    }
  }

  const subsystemItems = [
    {
      id: "users" as SettingsSection,
      title: "Team & RBAC",
      icon: Users,
      headline: `${users.length} Active Operators`,
      subline:
        invites.length > 0
          ? `${invites.length} pending invite${invites.length === 1 ? "" : "s"}`
          : "No pending invites",
      status: invites.length > 0 ? "warning" : "healthy",
      statusText:
        invites.length > 0 ? `${invites.length} Pending` : "Ready",
      actionLabel: "Manage team",
    },
    {
      id: "registries" as SettingsSection,
      title: "Docker Registries",
      icon: Boxes,
      headline: `${registries.length} Registries Connected`,
      subline:
        registries.length > 0
          ? registries.map((r) => r.name).join(", ")
          : "No private registry authenticated",
      status: registries.length > 0 ? "healthy" : "warning",
      statusText: registries.length > 0 ? "Authenticated" : "Action Needed",
      actionLabel: "Configure registries",
    },
    {
      id: "storage" as SettingsSection,
      title: "S3 Object Storage",
      icon: HardDrive,
      headline: `${s3Buckets.length} Configured Buckets`,
      subline: defaultBucket
        ? `Default: ${defaultBucket.name}`
        : "No storage bucket active",
      status: s3Buckets.length > 0 ? "healthy" : "warning",
      statusText: s3Buckets.length > 0 ? "Storage Ready" : "Unconfigured",
      actionLabel: "Manage buckets",
    },
    {
      id: "git" as SettingsSection,
      title: "Git Providers",
      icon: FolderGit2,
      headline:
        gitProviders.length > 0
          ? `${gitProviders[0]?.type === "github" ? "GitHub" : "GitLab"} Synced`
          : "No Git Provider",
      subline: `${syncedRepos.length} repositories enabled for webhook CI`,
      status: gitProviders.length > 0 ? "healthy" : "neutral",
      statusText: gitProviders.length > 0 ? "Webhooks Active" : "Disconnected",
      actionLabel: "Manage providers",
    },
    {
      id: "backups" as SettingsSection,
      title: "Backups & Snapshots",
      icon: Archive,
      headline: `${snapshots.length} Snapshots Retained`,
      subline: `Automated ${settings.backupSchedule?.frequency || "daily"} at 03:00 UTC`,
      status: snapshots.length > 0 ? "healthy" : "warning",
      statusText: snapshots.length > 0 ? "Automated" : "No Backups",
      actionLabel: "Configure backups",
    },
    {
      id: "domain" as SettingsSection,
      title: "Cluster Domain",
      icon: Globe,
      headline: domainConfig?.domain || "edge.gettako.dev",
      subline: "Let's Encrypt automated TLS certificate renewal",
      status: domainConfig?.sslActive ? "healthy" : "warning",
      statusText: domainConfig?.sslActive ? "SSL Active" : "DNS Degraded",
      actionLabel: "Manage domain",
    },
    {
      id: "notifications" as SettingsSection,
      title: "Notifications",
      icon: Bell,
      headline:
        activeChannels.length > 0
          ? `${activeChannels.join(", ")} Active`
          : "No Channels Configured",
      subline: settings.notificationsEnabled
        ? "Alert broadcasts for node outages & deploy failures"
        : "Platform notifications are currently disabled",
      status:
        settings.notificationsEnabled && activeChannels.length > 0
          ? "healthy"
          : "warning",
      statusText:
        settings.notificationsEnabled && activeChannels.length > 0
          ? "Broadcasting"
          : "Muted",
      actionLabel: "Configure alerts",
    },
    {
      id: "network" as SettingsSection,
      title: "Daemon & Security",
      icon: Radio,
      headline: `gRPC Port ${settings.masterGrpcPort || DEFAULT_PORTS.GRPC}`,
      subline: `Heartbeat ${settings.telemetryIntervalSec || 5}s interval with root mTLS`,
      status: "healthy",
      statusText: "Strict mTLS",
      actionLabel: "Inspect daemon",
    },
  ]

  // Subsystems that need attention, surfaced above the matrix so they aren't
  // lost among the healthy ones below — same weight as everything else there.
  const attentionItems = subsystemItems.filter(
    (item) => item.status === "warning"
  )

  return (
    <div className="space-y-6">
      {/* 1. Control plane */}
      <div className="space-y-5 rounded-lg border border-border bg-card p-5 shadow-xs sm:p-6">
        <SettingsSectionHeader
          icon={Sliders}
          title="Tako Control Plane Specifications"
          description="State lives on one master; workers run its commands."
          action={
            <div
              className={cn(
                "inline-flex items-center gap-1.5 rounded border px-2.5 py-1 font-mono text-[11px] font-medium",
                isClusterHealthy
                  ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-500"
                  : "border-amber-500/30 bg-amber-500/10 text-amber-500"
              )}
            >
              <CheckCircle2 className="size-3" />
              <span>
                {isClusterHealthy ? "All nodes online" : "Nodes offline"}
              </span>
            </div>
          }
        />

        {/* Telemetry Metrics Grid */}
        <div className="grid grid-cols-2 gap-4 rounded-lg border border-border bg-muted/20 p-4 font-mono text-xs sm:grid-cols-4">
          <div className="space-y-1">
            <span className="block font-sans text-[11px] text-muted-foreground">
              Control Plane
            </span>
            <span className="font-semibold text-foreground">
              Single master
            </span>
            <span className="block truncate text-[10px] text-muted-foreground">
              {masterNode?.name || "No master"} · SQLite
            </span>
          </div>

          <div className="space-y-1">
            <span className="block font-sans text-[11px] text-muted-foreground">
              gRPC Transport
            </span>
            <span className="font-semibold text-foreground">
              Port {settings.masterGrpcPort || DEFAULT_PORTS.GRPC}
            </span>
            <span className="flex items-center gap-1 text-[10px] text-emerald-500">
              <ShieldCheck className="size-3" />
              <span>HTTP/2 mTLS</span>
            </span>
          </div>

          <div className="space-y-1">
            <span className="block font-sans text-[11px] text-muted-foreground">
              Master Endpoint
            </span>
            <span className="block truncate font-semibold text-foreground">
              {masterIp}
            </span>
          </div>

          <div className="space-y-1">
            <span className="block font-sans text-[11px] text-muted-foreground">
              Nodes
            </span>
            <span className="font-semibold text-foreground">
              {onlineNodes.length} / {nodes.length} Online
            </span>
          </div>
        </div>

        {/* Platform Version & Updates Banner */}
        <div className="flex flex-col gap-3 rounded-lg border border-border bg-muted/10 p-4 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex items-center gap-3">
            <div className="flex size-9 shrink-0 items-center justify-center rounded-md border border-primary/20 bg-primary/10 text-primary">
              <ArrowUpCircle className="size-4" />
            </div>
            <div>
              <div className="flex items-center gap-2">
                <span className="text-xs font-semibold text-foreground">
                  Tako Platform Core:{" "}
                  {systemVersion?.currentVersion || "unknown"}
                </span>
                {systemVersion?.updateAvailable ? (
                  <span className="rounded border border-primary/20 bg-primary/10 px-1.5 py-0.5 font-mono text-[10px] font-medium text-primary">
                    Update Available
                    {systemVersion.commitsBehind
                      ? ` (${systemVersion.commitsBehind} commits behind)`
                      : ""}
                  </span>
                ) : systemVersion?.updateStatus === "up_to_date" ? (
                  <span className="rounded border border-emerald-500/20 bg-emerald-500/10 px-1.5 py-0.5 font-mono text-[10px] font-medium text-emerald-500">
                    Up to date
                  </span>
                ) : (
                  <span className="rounded border border-border bg-muted px-1.5 py-0.5 font-mono text-[10px] font-medium text-muted-foreground">
                    Update status unknown
                  </span>
                )}
              </div>
              <p className="text-[11px] text-muted-foreground">
                {systemVersion?.releaseNotes ||
                  "Check for updates to compare this build with main."}
              </p>
            </div>
          </div>

          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={handleCheckUpdate}
              disabled={isCheckingUpdate}
              className="gap-1.5 text-xs"
            >
              <RefreshCw
                className={cn("size-3.5", isCheckingUpdate && "animate-spin")}
              />
              <span>{isCheckingUpdate ? "Checking..." : "Check Updates"}</span>
            </Button>
            <Button
              type="button"
              size="sm"
              onClick={() => setUpdateModalOpen(true)}
              className="gap-1.5 text-xs"
            >
              <ArrowUpCircle className="size-3.5" />
              <span>Update Platform</span>
            </Button>
          </div>
        </div>
      </div>

      {/* 2. Proactive Attention Notice (subsystems that need action, if any) */}
      {attentionItems.length > 0 && (
        <div className="space-y-2.5 rounded-lg border border-amber-500/20 bg-amber-500/5 p-4">
          <div className="flex items-center gap-2.5 text-xs">
            <Info className="size-4 shrink-0 text-amber-500" />
            <span className="text-foreground">
              <strong>
                {attentionItems.length} subsystem
                {attentionItems.length > 1 ? "s" : ""}
              </strong>{" "}
              need
              {attentionItems.length > 1 ? "" : "s"} attention before the
              cluster is fully configured.
            </span>
          </div>
          <div className="divide-y divide-amber-500/15 overflow-hidden rounded-md border border-amber-500/20 bg-background/50">
            {attentionItems.map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => onNavigateToTab?.(item.id)}
                className="flex w-full items-center justify-between gap-3 px-3 py-2 text-left text-xs transition-colors hover:bg-amber-500/5"
              >
                <span className="flex min-w-0 items-center gap-2">
                  <span className="size-1.5 shrink-0 rounded-full bg-amber-500" />
                  <span className="truncate font-medium text-foreground">
                    {item.title}
                  </span>
                  <span className="shrink-0 text-[11px] text-muted-foreground">
                    — {item.statusText}
                  </span>
                </span>
                <span className="inline-flex shrink-0 items-center gap-1 font-mono text-[11px] font-medium text-amber-500">
                  <span>Review</span>
                  <ArrowRight className="size-3" />
                </span>
              </button>
            ))}
          </div>
        </div>
      )}

      {/* 3. Platform Configuration & Subsystem Matrix (8 Domains) */}
      <div className="space-y-4 rounded-lg border border-border bg-card p-5 shadow-xs sm:p-6">
        <SettingsSectionHeader
          icon={Server}
          title="Platform Subsystem & Configuration Readiness"
          description="At-a-glance operational verification across all 8 cluster configuration domains."
          action={
            <span className="font-mono text-xs text-muted-foreground">
              {runningServices.length} / {services.length} Services Active
            </span>
          }
        />

        <div className="grid grid-cols-1 gap-3.5 md:grid-cols-2">
          {subsystemItems.map((item) => {
            const Icon = item.icon
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => onNavigateToTab?.(item.id)}
                aria-label={`Configure ${item.title}`}
                className="group flex w-full items-center justify-between gap-4 rounded-lg border border-border bg-card p-4 text-left transition-colors hover:border-primary/40 hover:bg-muted/10 focus-visible:ring-1 focus-visible:ring-ring focus-visible:outline-none"
              >
                <div className="flex min-w-0 items-start gap-3.5">
                  <div className="flex size-9 shrink-0 items-center justify-center rounded-md border border-border bg-muted/40 text-primary transition-colors group-hover:border-primary/30 group-hover:bg-primary/10">
                    <Icon className="size-4" />
                  </div>
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-xs font-semibold text-foreground transition-colors group-hover:text-primary">
                        {item.title}
                      </span>
                      <span
                        className={cn(
                          "rounded px-1.5 py-0.5 font-mono text-[10px] font-medium",
                          item.status === "healthy" &&
                            "border border-emerald-500/30 bg-emerald-500/10 text-emerald-500",
                          item.status === "warning" &&
                            "border border-amber-500/30 bg-amber-500/10 text-amber-500",
                          item.status === "neutral" &&
                            "border border-border bg-muted text-muted-foreground"
                        )}
                      >
                        {item.statusText}
                      </span>
                    </div>

                    <p className="truncate font-mono text-xs font-medium text-foreground">
                      {item.headline}
                    </p>
                    <p className="line-clamp-1 text-[11px] text-muted-foreground">
                      {item.subline}
                    </p>
                  </div>
                </div>

                <div className="flex size-8 shrink-0 items-center justify-center rounded-md border border-border bg-muted/20 text-muted-foreground transition-all group-hover:border-primary/40 group-hover:bg-primary/10 group-hover:text-primary">
                  <ArrowRight className="size-3.5 transition-transform group-hover:translate-x-0.5" />
                </div>
              </button>
            )
          })}
        </div>

        {/* Compact workload summary footer */}
        <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border pt-4 text-xs text-muted-foreground">
          <div className="flex items-center gap-2 font-mono text-[11px]">
            <Clock className="size-3.5 text-muted-foreground" />
            <span>
              Telemetry Heartbeat: {settings.telemetryIntervalSec || 5}s stream
            </span>
          </div>
          <div className="font-mono text-[11px]">
            <span>Active Workload: </span>
            <span className="font-semibold text-foreground">
              {runningServices.length} containers
            </span>
            <span> across </span>
            <span className="font-semibold text-foreground">
              {onlineNodes.length} edge hosts
            </span>
          </div>
        </div>
      </div>

      {/* Update Platform Dialog */}
      <Dialog open={updateModalOpen} onOpenChange={setUpdateModalOpen}>
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ArrowUpCircle className="size-4 shrink-0 text-primary" />
              <span>Update Tako Platform Core</span>
            </DialogTitle>
            <DialogDescription className="text-xs">
              Initiate an automated rolling update across the Tako control plane
              and connected worker agents.
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-3 py-2 text-xs">
            <div className="flex items-center justify-between rounded-lg border border-border bg-muted/20 p-3">
              <div>
                <span className="block font-mono text-[10px] text-muted-foreground">
                  CURRENT VERSION
                </span>
                <span className="font-mono font-semibold text-foreground">
                  {systemVersion?.currentVersion || "unknown"}
                </span>
              </div>
              <span className="font-mono text-xs text-muted-foreground">→</span>
              <div className="text-right">
                <span className="block font-mono text-[10px] text-muted-foreground">
                  TARGET VERSION
                </span>
                <span className="font-mono font-semibold text-primary">
                  {switchOption?.target?.label ||
                    systemVersion?.latestVersion ||
                    systemVersion?.currentVersion ||
                    "unknown"}
                </span>
              </div>
            </div>

            {/* Target Component Selection */}
            <div className="space-y-1.5 pb-2">
              <label className="text-[11px] font-medium text-foreground">
                Update Scope
              </label>
              <div className="grid grid-cols-2 gap-2">
                {[
                  {
                    id: "all" as const,
                    label: "Whole cluster",
                    desc: "One node at a time, checked",
                  },
                  {
                    id: "traefik" as const,
                    label: "Traefik Ingress",
                    desc: "Cluster reverse proxies",
                  },
                ].map((item) => (
                  <button
                    key={item.id}
                    type="button"
                    disabled={isUpdating}
                    onClick={() => setUpdateTarget(item.id)}
                    className={cn(
                      "flex flex-col items-start rounded-md border p-2 text-left transition-colors",
                      updateTarget === item.id
                        ? "border-primary bg-primary/10 text-primary"
                        : "border-border bg-muted/20 text-muted-foreground hover:bg-muted/40"
                    )}
                  >
                    <span className="text-[11px] font-semibold text-foreground">
                      {item.label}
                    </span>
                    <span className="text-[10px] text-muted-foreground">
                      {item.desc}
                    </span>
                  </button>
                ))}
              </div>
            </div>

            {updateTarget === "all" && channelInfo && (
              <div className="space-y-1.5 pb-2">
                <span className="block text-[11px] font-medium text-foreground">
                  Channel
                </span>
                <div className="grid grid-cols-2 gap-2">
                  {channelInfo.options.map((option) => {
                    const selected =
                      (pickedChannel ?? channelInfo.channel) === option.channel
                    return (
                      <button
                        key={option.channel}
                        type="button"
                        aria-pressed={selected}
                        disabled={isUpdating || isOtaRunning(otaRun)}
                        onClick={() => {
                          setPickedChannel(option.channel)
                          setConfirmSwitch(false)
                        }}
                        className={cn(
                          "rounded-md border p-2 text-left text-[11px] font-semibold capitalize transition-colors",
                          selected
                            ? "border-primary bg-primary/10 text-primary"
                            : "border-border bg-muted/20 text-foreground hover:bg-muted/40"
                        )}
                      >
                        {option.channel}
                      </button>
                    )
                  })}
                </div>
                {switchOption && !switchOption.allowed && (
                  <p className="text-[11px] leading-relaxed text-destructive">
                    {switchOption.reason}
                  </p>
                )}
                {switchOption?.allowed && switchOption.requiresConfirmation && (
                  <label className="flex items-start gap-2 text-[11px] leading-relaxed text-muted-foreground">
                    <input
                      type="checkbox"
                      className="mt-0.5"
                      checked={confirmSwitch}
                      onChange={(e) => setConfirmSwitch(e.target.checked)}
                    />
                    <span>{switchOption.reason}</span>
                  </label>
                )}
              </div>
            )}

            <div className="space-y-1.5 rounded-lg border border-primary/20 bg-primary/5 p-3 text-xs">
              <div className="flex items-center gap-1.5 font-semibold text-primary">
                <ShieldCheck className="size-3.5 shrink-0" />
                <span>Snapshot first, checked per node</span>
              </div>
              <p className="text-[11px] leading-relaxed text-muted-foreground">
                A database snapshot is taken before anything restarts. The
                whole-cluster update builds the new version while everything
                keeps running, then restarts workers one at a time and the
                master last. A node that does not come back on the new build is
                restored to its previous containers and the update stops there.
                Traefik is restarted without these checks.
              </p>
            </div>

            {updateTarget === "all" &&
            !switchOption &&
            systemVersion?.incoming?.length ? (
              <div className="space-y-1.5">
                <span className="text-[11px] font-medium text-foreground">
                  Coming in (
                  {systemVersion.commitsBehind ?? systemVersion.incoming.length}
                  )
                </span>
                <ul className="max-h-32 space-y-1 overflow-y-auto rounded-md border border-border bg-muted/20 p-2">
                  {systemVersion.incoming.map((c) => (
                    <li key={c.sha} className="flex gap-2 text-[11px]">
                      <span className="shrink-0 font-mono text-muted-foreground">
                        {c.sha.slice(0, 7)}
                      </span>
                      <span className="min-w-0 break-words text-foreground">
                        {c.title}
                      </span>
                    </li>
                  ))}
                  {(systemVersion.commitsBehind ?? 0) >
                    systemVersion.incoming.length && (
                    <li className="text-[11px] text-muted-foreground">
                      and{" "}
                      {(systemVersion.commitsBehind ?? 0) -
                        systemVersion.incoming.length}{" "}
                      more
                    </li>
                  )}
                </ul>
              </div>
            ) : null}

            {updateTarget === "all" && !switchOption && nodes.length > 1 && (
              <div className="space-y-1.5">
                <span className="text-[11px] font-medium text-foreground">
                  Only these nodes
                  <span className="font-normal text-muted-foreground">
                    {" "}
                    (none selected means every node)
                  </span>
                </span>
                <div className="flex flex-wrap gap-x-4 gap-y-1">
                  {nodes.map((node) => (
                    <label
                      key={node.id}
                      className="flex items-center gap-1.5 text-[11px] text-muted-foreground"
                    >
                      <input
                        type="checkbox"
                        disabled={isUpdating || isOtaRunning(otaRun)}
                        checked={otaNodeIds.includes(node.id)}
                        onChange={(e) =>
                          setOtaNodeIds((ids) =>
                            e.target.checked
                              ? [...ids, node.id]
                              : ids.filter((id) => id !== node.id)
                          )
                        }
                      />
                      {node.name}
                    </label>
                  ))}
                </div>
              </div>
            )}

            {otaRun && updateTarget === "all" && (
              <OtaProgress run={otaRun} reconnecting={otaReconnecting} />
            )}
            {otaError && (
              <p className="text-[11px] text-destructive">{otaError}</p>
            )}

            {updateDone && (
              <div className="flex items-center gap-2 rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs font-medium text-emerald-500">
                <CheckCircle2 className="size-4 shrink-0" />
                <span>
                  Update dispatched successfully! Control plane and nodes are
                  reloading.
                </span>
              </div>
            )}
          </div>

          <DialogFooter className="gap-2 pt-2 sm:gap-2.5">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={isUpdating}
              onClick={() => setUpdateModalOpen(false)}
              className="text-xs"
            >
              Cancel
            </Button>
            <Button
              type="button"
              size="sm"
              disabled={
                isUpdating ||
                updateDone ||
                switchBlocked ||
                (updateTarget === "all" && isOtaRunning(otaRun))
              }
              onClick={handleStartUpdate}
              className="gap-1.5 text-xs"
            >
              {isUpdating ? (
                <>
                  <Loader2 className="size-3.5 animate-spin" />
                  <span>Applying Rolling Update...</span>
                </>
              ) : (
                <>
                  <ArrowUpCircle className="size-3.5" />
                  <span>
                    {switchOption
                      ? `Move to ${switchOption.channel}`
                      : "Start Update"}
                  </span>
                </>
              )}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

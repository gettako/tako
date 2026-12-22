"use client"

import * as React from "react"
import {
  Archive,
  ArrowRight,
  ArrowUpCircle,
  Bell,
  Boxes,
  CheckCircle2,
  FolderGit2,
  Globe,
  HardDrive,
  Info,
  Loader2,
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
import {
  useRegistries,
  useSnapshots,
  useSystemDatabase,
  useUserInvites,
  useUsers,
} from "@/hooks/use-settings"
import { formatBytes } from "@/lib/adapters"
import { resolveClusterDnsTargetIp } from "@/lib/domain"
import { failureMessage } from "@/lib/failure"
import { cn } from "@/lib/utils"

interface OverviewPanelProps {
  onNavigateToTab?: (tab: SettingsSection) => void
}

/** What a row says while its list is missing, so an unread list is not counted as empty. */
function notLoaded(query: { data?: unknown; isError: boolean }) {
  if (query.data) return undefined
  return {
    headline: query.isError ? "Could not load" : "Loading...",
    subline: "",
    status: "neutral",
    statusText: "Unknown",
  }
}

export function OverviewPanel({ onNavigateToTab }: OverviewPanelProps) {
  const {
    nodes,
    services,
    settings,
    domainConfig,
    gitProviders,
    syncedRepos,
    systemVersion,
    checkSystemVersion,
    updateSystem,
  } = usePlatformData()

  const usersQuery = useUsers()
  const { data: users = [] } = usersQuery
  const invitesQuery = useUserInvites()
  const { data: invites = [] } = invitesQuery
  const registriesQuery = useRegistries()
  const { data: registries = [] } = registriesQuery
  const snapshotsQuery = useSnapshots()
  const { snapshots = [], warning: snapshotsWarning } =
    snapshotsQuery.data ?? {}
  const { data: database } = useSystemDatabase()
  const databaseSize = database?.available
    ? ` ${formatBytes(database.sizeBytes + database.walBytes)}`
    : ""

  const [updateModalOpen, setUpdateModalOpen] = React.useState(false)
  const [isCheckingUpdate, setIsCheckingUpdate] = React.useState(false)
  const [updateCheckError, setUpdateCheckError] = React.useState("")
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

  const isGitConnected = gitProviders.some((provider) => provider.connected)
  const s3Buckets = settings.s3Buckets || []
  const defaultBucket = s3Buckets.find((b) => b.isDefault) || s3Buckets[0]

  // Active notification channels
  const activeChannels: string[] = []
  if (settings.webhookUrl) activeChannels.push("Discord")
  if (settings.slackWebhookUrl) activeChannels.push("Slack")
  if (settings.telegramEnabled) activeChannels.push("Telegram")

  const handleCheckUpdate = async () => {
    setIsCheckingUpdate(true)
    setUpdateCheckError("")
    try {
      await checkSystemVersion()
    } catch (error) {
      setUpdateCheckError(failureMessage("check for updates", error))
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
    setOtaError("")
    try {
      await updateSystem(updateTarget)
      setUpdateDone(true)
      setTimeout(() => {
        setUpdateModalOpen(false)
        setUpdateDone(false)
      }, 2000)
    } catch (error) {
      setOtaError(failureMessage("update Traefik", error))
    } finally {
      setIsUpdating(false)
    }
  }

  const subsystemItems = [
    {
      id: "users" as SettingsSection,
      title: "Team",
      icon: Users,
      headline: `${users.length} user${users.length === 1 ? "" : "s"}`,
      subline:
        invites.length > 0
          ? `${invites.length} pending invite${invites.length === 1 ? "" : "s"}`
          : "No pending invites",
      status: invites.length > 0 ? "warning" : "healthy",
      statusText: invites.length > 0 ? `${invites.length} Pending` : "Ready",
      ...notLoaded(usersQuery),
      ...notLoaded(invitesQuery),
      actionLabel: "Manage team",
    },
    {
      id: "registries" as SettingsSection,
      title: "Docker Registries",
      icon: Boxes,
      headline: `${registries.length} Registries Configured`,
      subline:
        registries.length > 0
          ? registries.map((r) => r.name).join(", ")
          : "No private registry",
      status: registries.length > 0 ? "neutral" : "warning",
      statusText: registries.length > 0 ? "Configured" : "Action Needed",
      ...notLoaded(registriesQuery),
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
      status: s3Buckets.length > 0 ? "neutral" : "warning",
      statusText: s3Buckets.length > 0 ? "Configured" : "Unconfigured",
      actionLabel: "Manage buckets",
    },
    {
      id: "git" as SettingsSection,
      title: "Git Providers",
      icon: FolderGit2,
      headline: gitProviders.length > 0 ? "GitHub" : "No Git Provider",
      subline: `${syncedRepos.length} repositories synced`,
      status: isGitConnected ? "healthy" : "neutral",
      statusText: isGitConnected ? "Connected" : "Disconnected",
      actionLabel: "Manage providers",
    },
    {
      id: "backups" as SettingsSection,
      title: "Backups & Snapshots",
      icon: Archive,
      headline: `${snapshots.length} Snapshots Retained`,
      subline: snapshotsWarning
        ? "The S3 bucket could not be read"
        : settings.backupSchedule?.enabled
          ? `Scheduled ${settings.backupSchedule.frequency}`
          : "No schedule enabled",
      status: snapshots.length > 0 && !snapshotsWarning ? "healthy" : "warning",
      statusText: settings.backupSchedule?.enabled
        ? "Scheduled"
        : snapshots.length > 0
          ? "Manual only"
          : "No Backups",
      ...notLoaded(snapshotsQuery),
      actionLabel: "Configure backups",
    },
    {
      id: "domain" as SettingsSection,
      title: "Cluster Domain",
      icon: Globe,
      headline: domainConfig?.domain || "No domain set",
      subline:
        domainConfig?.domain && domainConfig.sslActive
          ? "Let's Encrypt renews the certificate automatically"
          : "",
      status: domainConfig?.sslActive ? "healthy" : "warning",
      statusText: domainConfig?.sslActive
        ? "SSL Active"
        : domainConfig?.domain
          ? "SSL not verified"
          : "Not set",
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
        ? "Deployment result notifications"
        : "Notifications are off",
      status:
        settings.notificationsEnabled && activeChannels.length > 0
          ? "healthy"
          : "warning",
      statusText:
        settings.notificationsEnabled && activeChannels.length > 0
          ? "On"
          : "Off",
      actionLabel: "Configure alerts",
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
      <div className="tk-enter space-y-5 border border-border bg-card p-5 sm:p-6">
        <SettingsSectionHeader
          icon={Sliders}
          title="Tako master"
          description="State lives on one master; agents run its commands."
          action={
            <div
              className={cn(
                "inline-flex items-center gap-1.5 border px-2.5 py-1 font-mono text-xs font-medium",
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
        <div className="grid grid-cols-2 gap-4 border-y border-border py-4 font-mono text-xs sm:grid-cols-4">
          <div className="space-y-1">
            <span className="block font-sans text-xs text-muted-foreground">
              Master
            </span>
            <span className="font-semibold text-foreground">Single master</span>
            <span className="block truncate text-xs text-muted-foreground">
              {masterNode?.name || "No master"} · SQLite{databaseSize}
            </span>
          </div>

          <div className="space-y-1">
            <span className="block font-sans text-xs text-muted-foreground">
              Agent connection
            </span>
            <span className="font-semibold text-foreground">
              Port {DEFAULT_PORTS.GRPC}
            </span>
            <span className="flex items-center gap-1 text-xs text-emerald-500">
              <ShieldCheck className="size-3" />
              <span>HTTP/2 mTLS</span>
            </span>
          </div>

          <div className="space-y-1">
            <span className="block font-sans text-xs text-muted-foreground">
              Master Endpoint
            </span>
            <span className="block truncate font-semibold text-foreground">
              {masterIp}
            </span>
          </div>

          <div className="space-y-1">
            <span className="block font-sans text-xs text-muted-foreground">
              Nodes
            </span>
            <span className="font-semibold text-foreground">
              {onlineNodes.length} / {nodes.length} Online
            </span>
          </div>
        </div>

        {/* Platform Version & Updates Banner */}
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex items-center gap-3">
            <div>
              <div className="flex items-center gap-2">
                <span className="text-xs font-semibold text-foreground">
                  Tako {systemVersion?.currentVersion || "unknown"}
                </span>
                {systemVersion?.updateAvailable ? (
                  <span className="border border-border bg-muted px-1.5 py-0.5 font-mono text-xs font-medium text-primary">
                    Update Available
                    {systemVersion.commitsBehind
                      ? ` (${systemVersion.commitsBehind} commits behind)`
                      : ""}
                  </span>
                ) : systemVersion?.updateStatus === "up_to_date" ? (
                  <span className="border border-emerald-500/20 bg-emerald-500/10 px-1.5 py-0.5 font-mono text-xs font-medium text-emerald-500">
                    Up to date
                  </span>
                ) : (
                  <span className="border border-border bg-muted px-1.5 py-0.5 font-mono text-xs font-medium text-muted-foreground">
                    Update status unknown
                  </span>
                )}
              </div>
              {updateCheckError ? (
                <p role="alert" className="text-xs text-destructive">
                  {updateCheckError}
                </p>
              ) : (
                <p className="text-xs text-muted-foreground">
                  {systemVersion?.releaseNotes ||
                    "Check for updates to compare this build with main."}
                </p>
              )}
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
              <span>Update Tako</span>
            </Button>
          </div>
        </div>
      </div>

      {/* 2. Proactive Attention Notice (settings that need action, if any) */}
      {attentionItems.length > 0 && (
        <div className="tk-enter space-y-2.5 border border-border bg-card p-4">
          <div className="flex items-center gap-2.5 text-xs">
            <Info className="size-4 shrink-0 text-amber-500" />
            <span className="text-foreground">
              <strong>
                {attentionItems.length} setting
                {attentionItems.length > 1 ? "s" : ""}
              </strong>{" "}
              need
              {attentionItems.length > 1 ? "" : "s"} attention.
            </span>
          </div>
          <div className="divide-y divide-border">
            {attentionItems.map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => onNavigateToTab?.(item.id)}
                className="flex w-full items-center justify-between gap-3 px-3 py-2 text-left text-xs transition-colors hover:bg-muted"
              >
                <span className="flex min-w-0 items-center gap-2">
                  <span className="size-1.5 shrink-0 bg-amber-500" />
                  <span className="truncate font-medium text-foreground">
                    {item.title}
                  </span>
                  <span className="shrink-0 text-xs text-muted-foreground">
                    — {item.statusText}
                  </span>
                </span>
                <span className="inline-flex shrink-0 items-center gap-1 font-mono text-xs font-medium text-amber-500">
                  <span>Review</span>
                  <ArrowRight className="size-3" />
                </span>
              </button>
            ))}
          </div>
        </div>
      )}

      {/* 3. Configuration status */}
      <div className="tk-enter space-y-4 border border-border bg-card p-5 sm:p-6">
        <SettingsSectionHeader
          icon={Server}
          title="Configuration"
          description="Configuration status for this cluster."
          action={
            <span className="font-mono text-xs text-muted-foreground">
              {runningServices.length} / {services.length} Services Active
            </span>
          }
        />

        <div className="grid grid-cols-1 gap-px overflow-hidden border border-border bg-border md:grid-cols-2">
          {subsystemItems.map((item) => {
            const Icon = item.icon
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => onNavigateToTab?.(item.id)}
                aria-label={`Configure ${item.title}`}
                className="group flex w-full items-center justify-between gap-4 bg-card p-4 text-left transition-colors hover:bg-muted focus-visible:ring-1 focus-visible:ring-ring focus-visible:outline-none"
              >
                <div className="flex min-w-0 items-start gap-3.5">
                  <div className="flex size-9 shrink-0 items-center justify-center text-primary transition-colors group-hover:border-primary/50 group-hover:bg-muted">
                    <Icon className="size-4" />
                  </div>
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-xs font-semibold text-foreground transition-colors group-hover:text-primary">
                        {item.title}
                      </span>
                      <span
                        className={cn(
                          "px-1.5 py-0.5 font-mono text-xs font-medium",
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
                    <p className="line-clamp-1 text-xs text-muted-foreground">
                      {item.subline}
                    </p>
                  </div>
                </div>

                <div className="flex size-8 shrink-0 items-center justify-center text-muted-foreground transition-all group-hover:border-primary/50 group-hover:bg-muted group-hover:text-primary">
                  <ArrowRight className="size-3.5 transition-transform group-hover:translate-x-0.5" />
                </div>
              </button>
            )
          })}
        </div>

        {/* Summary footer */}
        <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border pt-4 text-xs text-muted-foreground">
          <div className="font-mono text-xs">
            <span className="font-semibold text-foreground">
              {runningServices.length} services
            </span>
            <span> running, </span>
            <span className="font-semibold text-foreground">
              {onlineNodes.length} nodes online
            </span>
          </div>
        </div>
      </div>

      {/* Update dialog */}
      <Dialog open={updateModalOpen} onOpenChange={setUpdateModalOpen}>
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ArrowUpCircle className="size-4 shrink-0 text-primary" />
              <span>Update Tako</span>
            </DialogTitle>
            <DialogDescription className="text-xs">
              Update the master and the agents on the nodes.
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-3 py-2 text-xs">
            <div className="flex items-center justify-between border-t border-border pt-3">
              <div>
                <span className="block font-mono text-xs text-muted-foreground">
                  CURRENT VERSION
                </span>
                <span className="font-mono font-semibold text-foreground">
                  {systemVersion?.currentVersion || "unknown"}
                </span>
              </div>
              <span className="font-mono text-xs text-muted-foreground">→</span>
              <div className="text-right">
                <span className="block font-mono text-xs text-muted-foreground">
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
              <label className="text-xs font-medium text-foreground">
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
                    label: "Traefik",
                    desc: "Cluster reverse proxies",
                  },
                ].map((item) => (
                  <button
                    key={item.id}
                    type="button"
                    disabled={isUpdating}
                    onClick={() => setUpdateTarget(item.id)}
                    className={cn(
                      "flex flex-col items-start border p-2 text-left transition-colors",
                      updateTarget === item.id
                        ? "border-primary bg-primary/10 text-primary"
                        : "border-border bg-muted/20 text-muted-foreground hover:bg-muted/40"
                    )}
                  >
                    <span className="text-xs font-semibold text-foreground">
                      {item.label}
                    </span>
                    <span className="text-xs text-muted-foreground">
                      {item.desc}
                    </span>
                  </button>
                ))}
              </div>
            </div>

            {updateTarget === "all" && channelInfo && (
              <div className="space-y-1.5 pb-2">
                <span className="block text-xs font-medium text-foreground">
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
                          "border p-2 text-left text-xs font-semibold capitalize transition-colors",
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
                  <p className="text-xs leading-relaxed text-destructive">
                    {switchOption.reason}
                  </p>
                )}
                {switchOption?.allowed && switchOption.requiresConfirmation && (
                  <label className="flex items-start gap-2 text-xs leading-relaxed text-muted-foreground">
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

            <div className="space-y-1.5 border-t border-border pt-3 text-xs">
              <div className="flex items-center gap-1.5 font-semibold text-primary">
                <ShieldCheck className="size-3.5 shrink-0" />
                <span>Snapshot first, checked per node</span>
              </div>
              <p className="text-xs leading-relaxed text-muted-foreground">
                A database snapshot is taken before anything restarts. The
                whole-cluster update builds the new version while everything
                keeps running, then restarts agents one at a time and the master
                last. A node that does not come back on the new build is
                restored to its previous containers and the update stops there.
                Traefik is restarted without these checks.
              </p>
            </div>

            {updateTarget === "all" &&
            !switchOption &&
            systemVersion?.incoming?.length ? (
              <div className="space-y-1.5">
                <span className="text-xs font-medium text-foreground">
                  Coming in (
                  {systemVersion.commitsBehind ?? systemVersion.incoming.length}
                  )
                </span>
                <ul className="max-h-32 space-y-1 overflow-y-auto border-t border-border pt-3">
                  {systemVersion.incoming.map((c) => (
                    <li key={c.sha} className="flex gap-2 text-xs">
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
                    <li className="text-xs text-muted-foreground">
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
                <span className="text-xs font-medium text-foreground">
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
                      className="flex items-center gap-1.5 text-xs text-muted-foreground"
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
              <p role="alert" className="text-xs text-destructive">
                {otaError}
              </p>
            )}

            {updateDone && (
              <div className="flex items-center gap-2 border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs font-medium text-emerald-500">
                <CheckCircle2 className="size-4 shrink-0" />
                <span>
                  Update started. The master and nodes are restarting.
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

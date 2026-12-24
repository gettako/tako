"use client"

import * as React from "react"
import {
  Archive,
  ArrowUpCircle,
  Bell,
  Boxes,
  CheckCircle2,
  ChevronRight,
  CircleAlert,
  FolderGit2,
  Globe,
  HardDrive,
  Loader2,
  RefreshCw,
  ShieldCheck,
  Sliders,
  Users,
} from "lucide-react"

import {
  ApiError,
  DEFAULT_PORTS,
  type ApiChannel,
  type ApiChannelInfo,
} from "@/lib/api"
import { OtaProgress } from "@/components/settings/ota-progress"
import { channelMove, channelMoveBlocked } from "@/lib/ota"
import {
  getChannelInfo,
  startOta,
  switchChannel,
} from "@/services/settings.service"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import type { SettingsSection } from "@/components/settings/settings-nav"
import { NODE_ROLE, NODE_STATUS } from "@/types/platform"
import { Checkbox } from "@/components/ui/checkbox"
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
  useOtaRun,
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

function count(n: number, noun: string, plural = `${noun}s`): string {
  return `${n} ${n === 1 ? noun : plural}`
}

/** What a row says while its data is missing, so an unread list is not counted as empty. */
function notLoaded(query: {
  data?: unknown
  isError?: boolean
  error?: unknown
}) {
  if (query.data) return undefined
  return {
    detail: query.isError || query.error ? "Could not load" : "Loading...",
    warning: false,
  }
}

export function OverviewPanel({ onNavigateToTab }: OverviewPanelProps) {
  const {
    nodes,
    settings,
    settingsQuery,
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
  const ota = useOtaRun()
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
  const isClusterHealthy =
    nodes.length > 0 && onlineNodes.length === nodes.length

  const isGitConnected = gitProviders.some((provider) => provider.connected)
  const s3Buckets = settings.s3Buckets || []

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
      await ota.setRun(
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

  // Registries, buckets, Git, a domain and alerts are optional: unset is not a problem.
  const sections: {
    id: SettingsSection
    title: string
    icon: React.ComponentType<{ className?: string }>
    detail: string
    warning?: boolean
  }[] = [
    {
      id: "users",
      title: "Team",
      icon: Users,
      detail: [
        count(users.length, "user"),
        invites.length > 0 && count(invites.length, "pending invite"),
      ]
        .filter(Boolean)
        .join(", "),
      ...notLoaded(usersQuery),
      ...notLoaded(invitesQuery),
    },
    {
      id: "registries",
      title: "Docker Registries",
      icon: Boxes,
      detail: registries.map((r) => r.name).join(", ") || "None",
      ...notLoaded(registriesQuery),
    },
    {
      id: "storage",
      title: "S3 Object Storage",
      icon: HardDrive,
      detail: s3Buckets.map((b) => b.name).join(", ") || "None",
      ...notLoaded(settingsQuery),
    },
    {
      id: "git",
      title: "Git Providers",
      icon: FolderGit2,
      detail: isGitConnected
        ? `GitHub, ${count(syncedRepos.length, "repository", "repositories")}`
        : "Not connected",
      ...notLoaded(settingsQuery),
    },
    {
      id: "backups",
      title: "Backups & Snapshots",
      icon: Archive,
      detail: snapshotsWarning
        ? "The S3 bucket could not be read"
        : snapshots.length === 0
          ? "None yet"
          : `${count(snapshots.length, "snapshot")}, ${
              settings.backupSchedule?.enabled
                ? settings.backupSchedule.frequency
                : "no schedule"
            }`,
      warning: Boolean(snapshotsWarning) || snapshots.length === 0,
      ...notLoaded(snapshotsQuery),
    },
    {
      id: "domain",
      title: "Cluster Domain",
      icon: Globe,
      detail: !domainConfig?.domain
        ? "Not set"
        : domainConfig.sslActive
          ? domainConfig.domain
          : `${domainConfig.domain}, SSL not verified`,
      warning: Boolean(domainConfig?.domain) && !domainConfig?.sslActive,
      ...notLoaded(settingsQuery),
    },
    {
      id: "notifications",
      title: "Notifications",
      icon: Bell,
      detail:
        settings.notificationsEnabled && activeChannels.length > 0
          ? activeChannels.join(", ")
          : "Off",
      ...notLoaded(settingsQuery),
    },
  ]

  const commitsBehind = systemVersion?.commitsBehind
  // The badge says it all when the build is current or a number of commits behind.
  const showsNote =
    systemVersion?.updateStatus !== "up_to_date" && !commitsBehind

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
                    {commitsBehind
                      ? `${commitsBehind} commit${commitsBehind === 1 ? "" : "s"} behind`
                      : `${systemVersion.latestVersion} available`}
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
              ) : showsNote ? (
                <p className="text-xs text-muted-foreground">
                  {systemVersion?.releaseNotes ||
                    "Check for updates to compare this build with main."}
                </p>
              ) : null}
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
              {ota.running ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <ArrowUpCircle className="size-3.5" />
              )}
              <span>{ota.running ? "Updating..." : "Update Tako"}</span>
            </Button>
          </div>
        </div>
      </div>

      <ul className="tk-enter divide-y divide-border border border-border bg-card">
        {sections.map(({ id, title, icon: Icon, detail, warning }) => (
          <li key={id}>
            <button
              type="button"
              onClick={() => onNavigateToTab?.(id)}
              aria-label={`Configure ${title}: ${detail}`}
              className="flex w-full items-center gap-3 px-5 py-3 text-left text-xs transition-colors outline-none hover:bg-muted focus-visible:bg-muted sm:px-6"
            >
              <Icon className="size-4 shrink-0 text-muted-foreground" />
              <span className="shrink-0 font-medium text-foreground">
                {title}
              </span>
              <span
                className={cn(
                  "ml-auto inline-flex min-w-0 items-center gap-1.5",
                  warning ? "text-amber-500" : "text-muted-foreground"
                )}
              >
                {warning && <CircleAlert className="size-3.5 shrink-0" />}
                <span className="truncate">{detail}</span>
              </span>
              <ChevronRight className="size-3.5 shrink-0 text-muted-foreground" />
            </button>
          </li>
        ))}
      </ul>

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
                        disabled={isUpdating || ota.running}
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
                    <Checkbox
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
                      <Checkbox
                        disabled={isUpdating || ota.running}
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

            {ota.run && updateTarget === "all" && (
              <OtaProgress run={ota.run} reconnecting={ota.reconnecting} />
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
                (updateTarget === "all" && (ota.running || ota.unknown))
              }
              onClick={handleStartUpdate}
              className="gap-1.5 text-xs"
            >
              {isUpdating ? (
                <>
                  <Loader2 className="size-3.5 animate-spin" />
                  <span>Applying Rolling Update...</span>
                </>
              ) : updateTarget === "all" && ota.running ? (
                <>
                  <Loader2 className="size-3.5 animate-spin" />
                  <span>Updating...</span>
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

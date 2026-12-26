"use client"

import * as React from "react"
import {
  ArrowCircleUpIcon,
  ArrowsClockwiseIcon,
  CheckCircleIcon,
  CircleNotchIcon,
  ShieldCheckIcon,
  SlidersIcon,
  WarningCircleIcon,
} from "@phosphor-icons/react"

import {
  ApiError,
  DEFAULT_PORTS,
  type ApiChannel,
  type ApiChannelInfo,
} from "@/lib/api"
import { OtaProgress } from "@/components/settings/ota-progress"
import {
  Disclosure,
  Segmented,
} from "@/components/settings/update-dialog-parts"
import { TraefikUpdateList } from "@/components/settings/traefik-update-list"
import { useTraefikUpdate } from "@/hooks/use-traefik-update"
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
  useSnapshots,
  useSystemDatabase,
  useUserInvites,
  useUsers,
} from "@/hooks/use-settings"
import { formatBytes, formatRelativeTime } from "@/lib/adapters"
import { resolveClusterDnsTargetIp } from "@/lib/domain"
import { failureMessage } from "@/lib/failure"
import { cn } from "@/lib/utils"

interface OverviewPanelProps {
  onNavigateToTab?: (tab: SettingsSection) => void
}

function count(n: number, noun: string): string {
  return `${n} ${noun}${n === 1 ? "" : "s"}`
}

/** What a fact says while its data is missing, so an unread list is not counted as empty. */
function notLoaded(query: {
  data?: unknown
  isError?: boolean
  error?: unknown
}) {
  if (query.data) return undefined
  return {
    value: query.isError || query.error ? "Could not load" : "Loading...",
    note: undefined,
    warning: undefined,
  }
}

export function OverviewPanel({ onNavigateToTab }: OverviewPanelProps) {
  const {
    nodes,
    settings,
    settingsQuery,
    domainConfig,
    systemVersion,
    checkSystemVersion,
  } = usePlatformData()

  const usersQuery = useUsers()
  const { data: users = [] } = usersQuery
  const invitesQuery = useUserInvites()
  const { data: invites = [] } = invitesQuery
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
  const ota = useOtaRun()
  const [otaError, setOtaError] = React.useState("")
  const [otaNodeIds, setOtaNodeIds] = React.useState<string[]>([])
  const [updateTarget, setUpdateTarget] = React.useState<"all" | "traefik">(
    "all"
  )
  const traefik = useTraefikUpdate(
    nodes,
    updateModalOpen && updateTarget === "traefik"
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

  const traefikLabel = traefik.running
    ? "Updating..."
    : traefik.rows.some((row) => row.state === "loading")
      ? "Checking..."
      : traefik.pending.length > 0
        ? `Update ${count(traefik.pending.length, "node")}`
        : traefik.rows.some((row) => row.state === "offline")
          ? "Nothing to update"
          : "Up to date"

  const lastSnapshotAt = snapshots
    .filter((snapshot) => snapshot.status === "completed")
    .map((snapshot) => snapshot.takenAt)
    .sort((a, b) => Date.parse(b) - Date.parse(a))[0]

  // A domain and alerts are optional: unset is not a problem.
  const facts: {
    id: SettingsSection
    label: string
    value: string
    note?: string
    /** Which of the two lines names a problem. */
    warning?: "value" | "note"
  }[] = [
    {
      id: "domain",
      label: "Domain",
      value: domainConfig?.domain || "Not set",
      note: !domainConfig?.domain
        ? undefined
        : domainConfig.sslActive
          ? "SSL active"
          : domainConfig.sslProblem
            ? `Browsers reject the certificate: ${domainConfig.sslProblem}`
            : "SSL not verified",
      warning:
        domainConfig?.domain && !domainConfig.sslActive ? "note" : undefined,
      ...notLoaded(settingsQuery),
    },
    {
      id: "backups",
      label: "Last snapshot",
      value: lastSnapshotAt ? formatRelativeTime(lastSnapshotAt) : "None yet",
      note: snapshotsWarning
        ? "S3 bucket could not be read"
        : !settingsQuery.data
          ? undefined
          : settings.backupSchedule?.enabled
            ? `Scheduled ${settings.backupSchedule.frequency}`
            : "No schedule",
      warning: snapshotsWarning ? "note" : lastSnapshotAt ? undefined : "value",
      ...notLoaded(snapshotsQuery),
    },
    {
      id: "users",
      label: "Team",
      value: count(users.length, "user"),
      note:
        invites.length > 0
          ? count(invites.length, "pending invite")
          : undefined,
      ...notLoaded(usersQuery),
      ...notLoaded(invitesQuery),
    },
    {
      id: "notifications",
      label: "Notifications",
      value:
        settings.notificationsEnabled && activeChannels.length > 0
          ? activeChannels.join(", ")
          : "Off",
      ...notLoaded(settingsQuery),
    },
  ]

  const commitsBehind = systemVersion?.commitsBehind
  const incoming = systemVersion?.incoming ?? []
  const currentVersion = systemVersion?.currentVersion || "unknown"
  const targetVersion =
    switchOption?.target?.label ||
    systemVersion?.latestVersion ||
    currentVersion
  // The badge says it all when the build is current or a number of commits behind.
  const showsNote =
    systemVersion?.updateStatus !== "up_to_date" && !commitsBehind

  return (
    <div className="space-y-6">
      {/* 1. Control plane */}
      <div className="tk-enter space-y-5 border border-border bg-card p-5 sm:p-6">
        <SettingsSectionHeader
          icon={SlidersIcon}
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
              <CheckCircleIcon className="size-3" />
              <span>
                {isClusterHealthy ? "All nodes online" : "Nodes offline"}
              </span>
            </div>
          }
        />

        {/* Telemetry Metrics Grid */}
        <div className="grid grid-cols-2 items-start gap-x-4 gap-y-5 border-b border-border pb-5 font-mono text-xs sm:grid-cols-4">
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
              <ShieldCheckIcon className="size-3" />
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

          {facts.map(({ id, label, value, note, warning }) => (
            <button
              key={id}
              type="button"
              onClick={() => onNavigateToTab?.(id)}
              className="group min-w-0 space-y-1 text-left outline-none"
            >
              <span className="block font-sans text-xs text-muted-foreground">
                {label}
              </span>
              <span
                className={cn(
                  "block truncate font-semibold underline-offset-4 group-hover:underline",
                  warning === "value" ? "text-amber-500" : "text-foreground"
                )}
              >
                {value}
              </span>
              {note && (
                <span
                  className={cn(
                    "flex items-center gap-1 text-xs",
                    warning === "note"
                      ? "text-amber-500"
                      : "text-muted-foreground"
                  )}
                >
                  {warning === "note" && (
                    <WarningCircleIcon className="size-3 shrink-0" />
                  )}
                  {note}
                </span>
              )}
            </button>
          ))}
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
              <ArrowsClockwiseIcon
                className={cn("size-3.5", isCheckingUpdate && "animate-spin")}
              />
              <span>{isCheckingUpdate ? "Checking..." : "Check Updates"}</span>
            </Button>
            <Button
              type="button"
              size="sm"
              onClick={() => {
                traefik.reset()
                setUpdateModalOpen(true)
              }}
              className="gap-1.5 text-xs"
            >
              {ota.running ? (
                <CircleNotchIcon className="size-3.5 animate-spin" />
              ) : (
                <ArrowCircleUpIcon className="size-3.5" />
              )}
              <span>{ota.running ? "Updating..." : "Update Tako"}</span>
            </Button>
          </div>
        </div>
      </div>

      <Dialog open={updateModalOpen} onOpenChange={setUpdateModalOpen}>
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ArrowCircleUpIcon className="size-4 shrink-0 text-primary" />
              <span className="min-w-0 break-words">Update Tako</span>
            </DialogTitle>
            <DialogDescription>
              {updateTarget === "all"
                ? "Takes a database snapshot, then restarts one node at a time, the master last. A node that does not come back is restored and the update stops."
                : "Moves Traefik to the version this Tako uses, one node at a time, the master last. Sites on a node drop briefly while it restarts."}
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-4">
            {!ota.running && (
              <Segmented
                label="What to update"
                options={[
                  { id: "all", label: "Whole cluster" },
                  { id: "traefik", label: "Traefik" },
                ]}
                value={updateTarget}
                onChange={(target) => {
                  setUpdateTarget(target)
                  setOtaError("")
                  traefik.reset()
                }}
                disabled={isUpdating || traefik.running}
              />
            )}

            {updateTarget === "all" && !ota.running && (
              <>
                <p className="font-mono text-sm text-foreground">
                  {currentVersion}
                  {targetVersion !== currentVersion && (
                    <>
                      <span
                        aria-hidden="true"
                        className="text-muted-foreground"
                      >
                        {" → "}
                      </span>
                      <span className="sr-only"> to </span>
                      {targetVersion}
                    </>
                  )}
                </p>

                {switchOption && !switchOption.allowed && (
                  <p className="text-xs leading-relaxed text-destructive">
                    {switchOption.reason}
                  </p>
                )}
                {switchOption?.allowed && switchOption.requiresConfirmation && (
                  <label className="flex items-start gap-2 text-xs leading-relaxed text-foreground">
                    <Checkbox
                      className="mt-0.5"
                      checked={confirmSwitch}
                      onChange={(e) => setConfirmSwitch(e.target.checked)}
                    />
                    <span>{switchOption.reason}</span>
                  </label>
                )}

                <div className="border-b border-border">
                  {!switchOption && incoming.length > 0 && (
                    <Disclosure
                      title="What changes"
                      value={count(commitsBehind ?? incoming.length, "commit")}
                    >
                      <ul className="max-h-48 space-y-1.5 overflow-y-auto text-xs">
                        {incoming.map((c) => (
                          <li key={c.sha} className="flex gap-2">
                            <span className="shrink-0 font-mono text-muted-foreground">
                              {c.sha.slice(0, 7)}
                            </span>
                            <span className="min-w-0 break-words text-foreground">
                              {c.title}
                            </span>
                          </li>
                        ))}
                        {(commitsBehind ?? 0) > incoming.length && (
                          <li className="text-muted-foreground">
                            and {(commitsBehind ?? 0) - incoming.length} more
                          </li>
                        )}
                      </ul>
                    </Disclosure>
                  )}
                  {(Boolean(channelInfo?.options.length) ||
                    nodes.length > 1) && (
                    <Disclosure
                      title="Options"
                      value={[
                        pickedChannel ?? channelInfo?.channel,
                        otaNodeIds.length > 0 && !switchOption
                          ? `${otaNodeIds.length} of ${count(nodes.length, "node")}`
                          : "all nodes",
                      ]
                        .filter(Boolean)
                        .join(", ")}
                    >
                      {channelInfo && channelInfo.options.length > 0 && (
                        <Segmented
                          label="Channel"
                          options={channelInfo.options.map(({ channel }) => ({
                            id: channel,
                            label: channel === "stable" ? "Stable" : "Nightly",
                          }))}
                          value={pickedChannel ?? channelInfo.channel}
                          onChange={(channel) => {
                            setPickedChannel(channel)
                            setConfirmSwitch(false)
                          }}
                          disabled={isUpdating}
                        />
                      )}
                      {!switchOption && nodes.length > 1 && (
                        <fieldset>
                          <legend className="mb-1 text-xs text-muted-foreground">
                            Only these nodes
                          </legend>
                          <div className="grid max-h-44 grid-cols-1 gap-x-4 overflow-y-auto sm:grid-cols-2">
                            {nodes.map((node) => (
                              <label
                                key={node.id}
                                className="flex min-h-11 min-w-0 items-center gap-2 text-sm text-foreground sm:min-h-8"
                              >
                                <Checkbox
                                  disabled={isUpdating}
                                  checked={otaNodeIds.includes(node.id)}
                                  onChange={(e) =>
                                    setOtaNodeIds((ids) =>
                                      e.target.checked
                                        ? [...ids, node.id]
                                        : ids.filter((id) => id !== node.id)
                                    )
                                  }
                                />
                                <span className="truncate" title={node.name}>
                                  {node.name}
                                </span>
                              </label>
                            ))}
                          </div>
                        </fieldset>
                      )}
                    </Disclosure>
                  )}
                </div>
              </>
            )}

            {updateTarget === "traefik" && !ota.running && (
              <TraefikUpdateList rows={traefik.rows} />
            )}

            {ota.run && (ota.running || updateTarget === "all") && (
              <OtaProgress run={ota.run} reconnecting={ota.reconnecting} />
            )}
            {otaError && (
              <p role="alert" className="text-xs text-destructive">
                {otaError}
              </p>
            )}
          </div>

          <DialogFooter className="gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={isUpdating}
              onClick={() => setUpdateModalOpen(false)}
              className="text-xs"
            >
              {ota.running || updateTarget === "traefik" ? "Close" : "Cancel"}
            </Button>
            {updateTarget === "traefik" && !ota.running ? (
              <Button
                type="button"
                size="sm"
                disabled={
                  traefik.running ||
                  traefik.pending.length === 0 ||
                  traefikLabel === "Checking..."
                }
                onClick={traefik.start}
                className="gap-1.5 text-xs"
              >
                {traefik.running && (
                  <CircleNotchIcon className="size-3.5 animate-spin" />
                )}
                <span>{traefikLabel}</span>
              </Button>
            ) : (
              <Button
                type="button"
                size="sm"
                disabled={
                  isUpdating || switchBlocked || ota.running || ota.unknown
                }
                onClick={handleStartOta}
                className="gap-1.5 text-xs"
              >
                {isUpdating ? (
                  <>
                    <CircleNotchIcon className="size-3.5 animate-spin" />
                    <span>Starting...</span>
                  </>
                ) : ota.running ? (
                  <>
                    <CircleNotchIcon className="size-3.5 animate-spin" />
                    <span>Updating...</span>
                  </>
                ) : (
                  <>
                    <ArrowCircleUpIcon className="size-3.5" />
                    <span>
                      {switchOption
                        ? `Move to ${switchOption.channel}`
                        : otaNodeIds.length > 0
                          ? `Update ${count(otaNodeIds.length, "node")}`
                          : "Start Update"}
                    </span>
                  </>
                )}
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

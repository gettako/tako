"use client"

import * as React from "react"
import {
  ArchiveIcon,
  ArrowCounterClockwiseIcon,
  ArrowsClockwiseIcon,
  CheckIcon,
  CircleNotchIcon,
  ClockIcon,
  CloudIcon,
  CopyIcon,
  HardDriveIcon,
  PencilSimpleIcon,
  PlayIcon,
  PlusIcon,
  TrashIcon,
  WarningIcon,
} from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  SearchableSelect,
  type SelectOption,
} from "@/components/ui/searchable-select"
import { usePlatformData } from "@/context/platform-data-context"
import {
  useCreateVolumeBackupConfig,
  useDeleteVolumeBackup,
  useDeleteVolumeBackupConfig,
  useRestoreVolumeBackup,
  useTriggerVolumeBackup,
  useUpdateVolumeBackupConfig,
  useVolumeBackupConfigs,
  useVolumeBackups,
} from "@/hooks/use-volume-backups"
import { formatDateTime } from "@/lib/adapters"
import { copyToClipboard } from "@/lib/clipboard"
import { confirmAction } from "@/lib/confirm"
import { cn } from "@/lib/utils"
import { formatBackupBytes } from "@/services/volume-backups.service"
import type {
  ProjectService,
  S3BucketConfig,
  VolumeBackup,
  VolumeBackupConfig,
} from "@/types/platform"

const EMPTY_BUCKETS: S3BucketConfig[] = []

interface ServiceVolumeBackupsTabProps {
  service: ProjectService
  onNavigateSettings?: () => void
}

export function ServiceVolumeBackupsTab({
  service,
  onNavigateSettings,
}: ServiceVolumeBackupsTabProps) {
  const { settings } = usePlatformData()
  const s3Buckets = settings.s3Buckets ?? EMPTY_BUCKETS
  const mountedVolumes = service.volumes || []

  const {
    data: configs = [],
    isLoading: isLoadingConfigs,
    refetch: refetchConfigs,
  } = useVolumeBackupConfigs(service.id)
  const {
    data: backups = [],
    isLoading: isLoadingBackups,
    refetch: refetchBackups,
  } = useVolumeBackups(service.id)

  const createConfigMutation = useCreateVolumeBackupConfig(service.id)
  const updateConfigMutation = useUpdateVolumeBackupConfig(service.id)
  const deleteConfigMutation = useDeleteVolumeBackupConfig(service.id)
  const triggerMutation = useTriggerVolumeBackup(service.id)
  const restoreMutation = useRestoreVolumeBackup(service.id)
  const deleteBackupMutation = useDeleteVolumeBackup(service.id)

  const [actionError, setActionError] = React.useState<string | null>(null)
  const [actionSuccess, setActionSuccess] = React.useState<string | null>(null)
  const [triggeringConfigId, setTriggeringConfigId] = React.useState<
    string | null
  >(null)
  const [copiedChecksumId, setCopiedChecksumId] = React.useState<string | null>(
    null
  )

  // Create / Edit plan modal state
  const [planModalOpen, setPlanModalOpen] = React.useState(false)
  const [editingConfig, setEditingConfig] =
    React.useState<VolumeBackupConfig | null>(null)
  const [volumeType, setVolumeType] = React.useState<"volume" | "bind">(
    "volume"
  )
  const [volumeSource, setVolumeSource] = React.useState("")
  const [volumeTarget, setVolumeTarget] = React.useState("")
  const [enabled, setEnabled] = React.useState(true)
  const [cronSchedule, setCronSchedule] = React.useState("0 3 * * *")
  const [retentionCount, setRetentionCount] = React.useState("7")
  const [destinationBucketId, setDestinationBucketId] = React.useState("")
  const [prefix, setPrefix] = React.useState("")
  const [formError, setFormError] = React.useState<string | null>(null)

  // Restore & Delete confirmation modals
  const [restoreTarget, setRestoreTarget] = React.useState<VolumeBackup | null>(
    null
  )
  const [deleteTarget, setDeleteTarget] = React.useState<VolumeBackup | null>(
    null
  )

  const bucketOptions: SelectOption[] = React.useMemo(
    () => [
      {
        value: "",
        label: "Local storage (node fallback)",
        description: "Store backup archive on the target node when S3 is unset",
      },
      ...s3Buckets.map((b) => ({
        value: b.id,
        label: `${b.name} (${b.bucket})`,
        description: `Region: ${b.region} • ${b.endpoint}`,
        badge: b.isDefault ? "DEFAULT" : undefined,
      })),
    ],
    [s3Buckets]
  )

  const openCreateModal = () => {
    const firstVol = mountedVolumes[0]
    setEditingConfig(null)
    setVolumeType(firstVol?.type === "bind" ? "bind" : "volume")
    setVolumeSource(firstVol?.source || "")
    setVolumeTarget(firstVol?.target || "")
    setEnabled(true)
    setCronSchedule("0 3 * * *")
    setRetentionCount("7")
    setDestinationBucketId(
      s3Buckets.find((b) => b.isDefault)?.id || s3Buckets[0]?.id || ""
    )
    setPrefix(`${service.slug}/volumes`)
    setFormError(null)
    setPlanModalOpen(true)
  }

  const openEditModal = (cfg: VolumeBackupConfig) => {
    setEditingConfig(cfg)
    setVolumeType(cfg.volumeType)
    setVolumeSource(cfg.volumeSource)
    setVolumeTarget(cfg.volumeTarget)
    setEnabled(cfg.enabled)
    setCronSchedule(cfg.cronSchedule)
    setRetentionCount(String(cfg.retentionCount))
    setDestinationBucketId(cfg.destinationBucketId || "")
    setPrefix(cfg.prefix || "")
    setFormError(null)
    setPlanModalOpen(true)
  }

  const handleSavePlan = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!volumeSource.trim() || !volumeTarget.trim()) {
      setFormError("Volume source and container mount target are required.")
      return
    }
    const parsedRetention = Number.parseInt(retentionCount, 10)
    if (!Number.isFinite(parsedRetention) || parsedRetention < 1) {
      setFormError("Retention count must be at least 1.")
      return
    }
    setFormError(null)
    setActionError(null)

    const payload = {
      volumeSource: volumeSource.trim(),
      volumeTarget: volumeTarget.trim(),
      volumeType,
      enabled,
      cronSchedule: cronSchedule.trim() || "0 3 * * *",
      retentionCount: parsedRetention,
      destinationBucketId,
      prefix: prefix.trim(),
    }

    try {
      if (editingConfig) {
        await updateConfigMutation.mutateAsync({
          configId: editingConfig.id,
          input: payload,
        })
        setActionSuccess("Volume backup plan updated.")
      } else {
        await createConfigMutation.mutateAsync(payload)
        setActionSuccess("Volume backup plan created.")
      }
      setPlanModalOpen(false)
      setTimeout(() => setActionSuccess(null), 3000)
    } catch (err) {
      setFormError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to save volume backup plan."
      )
    }
  }

  const handleTriggerNow = async (cfg: VolumeBackupConfig) => {
    if (triggeringConfigId) return
    setActionError(null)
    setTriggeringConfigId(cfg.id)
    try {
      await triggerMutation.mutateAsync({
        configId: cfg.id,
        volumeSource: cfg.volumeSource,
        volumeTarget: cfg.volumeTarget,
        volumeType: cfg.volumeType,
        destinationBucketId: cfg.destinationBucketId || undefined,
        prefix: cfg.prefix || undefined,
      })
      setActionSuccess(`Backup triggered for ${cfg.volumeSource}.`)
      setTimeout(() => setActionSuccess(null), 3000)
    } catch (err) {
      setActionError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to trigger volume backup."
      )
    } finally {
      setTriggeringConfigId(null)
    }
  }

  const handleDeleteConfig = async (cfg: VolumeBackupConfig) => {
    const confirmed = await confirmAction({
      title: `Delete the backup plan for ${cfg.volumeSource}?`,
      description: "No new backups are made. Existing backups stay.",
      label: "Delete plan",
      destructive: true,
    })
    if (!confirmed) return
    setActionError(null)
    try {
      await deleteConfigMutation.mutateAsync(cfg.id)
      setActionSuccess("Backup plan removed.")
      setTimeout(() => setActionSuccess(null), 3000)
    } catch (err) {
      setActionError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to delete backup plan."
      )
    }
  }

  const handleConfirmRestore = async () => {
    if (!restoreTarget) return
    setActionError(null)
    try {
      await restoreMutation.mutateAsync(restoreTarget.id)
      setActionSuccess(
        `Restore completed for ${restoreTarget.volumeSource} (${restoreTarget.filename}).`
      )
      setRestoreTarget(null)
      setTimeout(() => setActionSuccess(null), 4000)
    } catch (err) {
      setActionError(
        err instanceof Error && err.message
          ? err.message
          : "Volume restore failed."
      )
      setRestoreTarget(null)
    }
  }

  const handleConfirmDeleteBackup = async () => {
    if (!deleteTarget) return
    setActionError(null)
    try {
      await deleteBackupMutation.mutateAsync(deleteTarget.id)
      setActionSuccess(`Deleted backup ${deleteTarget.filename}.`)
      setDeleteTarget(null)
      setTimeout(() => setActionSuccess(null), 3000)
    } catch (err) {
      setActionError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to delete volume backup."
      )
      setDeleteTarget(null)
    }
  }

  const handleCopyChecksum = async (backup: VolumeBackup) => {
    if (!backup.checksum) return
    if (await copyToClipboard(backup.checksum)) {
      setCopiedChecksumId(backup.id)
      setTimeout(() => setCopiedChecksumId(null), 2000)
    }
  }

  const statusBadge = (status: string) => {
    switch (status) {
      case "completed":
        return "border-emerald-500/30 bg-emerald-500/10 text-emerald-500"
      case "running":
      case "restoring":
        return "border-border bg-muted text-foreground"
      case "failed":
        return "border-rose-500/40 bg-rose-500/10 text-rose-500"
      default:
        return "border-border bg-muted/50 text-muted-foreground"
    }
  }

  const bucketLabel = (bucketId: string) => {
    if (!bucketId) return "Local storage"
    const match = s3Buckets.find((b) => b.id === bucketId)
    return match ? `${match.name} (${match.bucket})` : bucketId
  }

  return (
    <div className="space-y-6">
      {/* Empty mounted volumes guidance */}
      {mountedVolumes.length === 0 && (
        <div className="flex flex-col gap-3 border border-amber-500/30 bg-amber-500/10 p-4 text-xs sm:flex-row sm:items-center sm:justify-between">
          <div className="flex items-start gap-2.5 text-amber-600 dark:text-amber-400">
            <HardDriveIcon className="mt-0.5 size-4 shrink-0" />
            <div>
              <p className="font-semibold">No persistent volumes mounted yet</p>
              <p className="mt-0.5 text-xs opacity-90">
                Attach a Docker named volume or bind mount under Service
                Settings &rarr; Storage &amp; Volumes, or specify a volume path
                manually when creating a backup plan.
              </p>
            </div>
          </div>
          {onNavigateSettings && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={onNavigateSettings}
              className="shrink-0"
            >
              Open Service Settings
            </Button>
          )}
        </div>
      )}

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
            className="text-rose-500"
          >
            Dismiss
          </Button>
        </div>
      )}

      {actionSuccess && (
        <div className="flex items-center gap-2 border border-emerald-500/30 bg-emerald-500/10 px-4 py-2.5 text-xs text-emerald-500">
          <CheckIcon className="size-4 shrink-0" />
          <span>{actionSuccess}</span>
        </div>
      )}

      {/* 1. Backup Plans / Schedules */}
      <div className="tk-enter overflow-hidden border border-border bg-card">
        <div className="flex flex-col gap-3 border-b border-border px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <h2 className="flex items-center gap-2 text-sm font-semibold text-foreground">
              <HardDriveIcon className="size-4 text-primary" />
              <span>Volume Backup Schedules</span>
            </h2>
            <p className="mt-0.5 text-xs text-muted-foreground">
              Schedule SHA-256 verified backups of persistent Docker volumes and
              bind mounts to S3 or local node storage. Backups are not
              encrypted.
            </p>
          </div>
          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                void refetchConfigs()
                void refetchBackups()
              }}
              disabled={isLoadingConfigs || isLoadingBackups}
            >
              <ArrowsClockwiseIcon
                className={cn(
                  "size-3.5",
                  (isLoadingConfigs || isLoadingBackups) && "animate-spin"
                )}
              />
              <span>Refresh</span>
            </Button>
            <Button type="button" size="sm" onClick={openCreateModal}>
              <PlusIcon className="size-3.5" />
              <span>Add Backup Plan</span>
            </Button>
          </div>
        </div>

        <div className="divide-y divide-border">
          {configs.length === 0 ? (
            <div className="px-4 py-8 text-center text-xs text-muted-foreground">
              No volume backup schedules configured yet. Click &ldquo;Add Backup
              Plan&rdquo; to protect your persistent data.
            </div>
          ) : (
            configs.map((cfg) => (
              <div
                key={cfg.id}
                className="flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between"
              >
                <div className="min-w-0 space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-mono text-xs font-semibold text-foreground">
                      {cfg.volumeSource} &rarr; {cfg.volumeTarget}
                    </span>
                    <span className="border border-border bg-muted/50 px-1.5 py-0.5 tk-label text-muted-foreground">
                      {cfg.volumeType}
                    </span>
                    <span
                      className={cn(
                        "border px-2 py-0.5 font-mono text-xs font-medium",
                        cfg.enabled
                          ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-500"
                          : "border-border bg-muted/50 text-muted-foreground"
                      )}
                    >
                      {cfg.enabled ? "Enabled" : "Paused"}
                    </span>
                  </div>
                  <div className="flex flex-wrap items-center gap-3 font-mono text-xs text-muted-foreground">
                    <span className="inline-flex items-center gap-1">
                      <ClockIcon className="size-3" />
                      {cfg.cronSchedule}
                    </span>
                    <span>Keep {cfg.retentionCount}</span>
                    <span className="inline-flex items-center gap-1">
                      <CloudIcon className="size-3" />
                      {bucketLabel(cfg.destinationBucketId)}
                    </span>
                    {cfg.lastBackupAt && (
                      <span>Last run: {formatDateTime(cfg.lastBackupAt)}</span>
                    )}
                  </div>
                </div>

                <div className="flex shrink-0 items-center gap-1.5">
                  <Button
                    type="button"
                    size="sm"
                    disabled={triggeringConfigId === cfg.id}
                    onClick={() => void handleTriggerNow(cfg)}
                  >
                    {triggeringConfigId === cfg.id ? (
                      <CircleNotchIcon className="size-3.5 animate-spin" />
                    ) : (
                      <PlayIcon className="size-3.5" />
                    )}
                    <span>Backup Now</span>
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    size="icon-sm"
                    onClick={() => openEditModal(cfg)}
                    aria-label={`Edit backup plan for ${cfg.volumeSource}`}
                  >
                    <PencilSimpleIcon className="size-3.5" />
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    size="icon-sm"
                    onClick={() => void handleDeleteConfig(cfg)}
                    aria-label={`Delete backup plan for ${cfg.volumeSource}`}
                    className="text-rose-500 hover:border-rose-500/50 hover:bg-rose-500/10"
                  >
                    <TrashIcon className="size-3.5" />
                  </Button>
                </div>
              </div>
            ))
          )}
        </div>
      </div>

      {/* 2. Backup History */}
      <div className="tk-enter overflow-hidden border border-border bg-card">
        <div className="border-b border-border px-4 py-3">
          <h2 className="flex items-center gap-2 text-sm font-semibold text-foreground">
            <ArchiveIcon className="size-4 text-primary" />
            <span>Volume Backup History</span>
            <span className="border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs text-muted-foreground">
              {backups.length}
            </span>
          </h2>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full text-left font-mono text-xs">
            <thead className="border-b border-border tk-label text-muted-foreground">
              <tr>
                <th className="px-4 py-2.5 font-semibold">Volume / Archive</th>
                <th className="hidden px-4 py-2.5 font-semibold md:table-cell">
                  Size
                </th>
                <th className="hidden px-4 py-2.5 font-semibold lg:table-cell">
                  Storage
                </th>
                <th className="hidden px-4 py-2.5 font-semibold xl:table-cell">
                  SHA-256
                </th>
                <th className="hidden px-4 py-2.5 font-semibold sm:table-cell">
                  Status
                </th>
                <th className="hidden px-4 py-2.5 font-semibold sm:table-cell">
                  Created
                </th>
                <th className="px-4 py-2.5 text-right font-semibold">
                  Actions
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {backups.length === 0 ? (
                <tr>
                  <td
                    colSpan={7}
                    className="px-4 py-8 text-center font-sans text-xs text-muted-foreground"
                  >
                    No volume backups recorded yet. Run &ldquo;Backup Now&rdquo;
                    on a plan above to capture your first archive.
                  </td>
                </tr>
              ) : (
                backups.map((b) => (
                  <tr
                    key={b.id}
                    className="transition-colors hover:bg-muted/20"
                  >
                    <td className="px-4 py-3 max-sm:w-full max-sm:max-w-0">
                      <div
                        className="truncate font-semibold text-foreground"
                        title={b.filename}
                      >
                        {b.filename}
                      </div>
                      <div className="truncate text-xs text-muted-foreground">
                        {b.volumeSource} &rarr; {b.volumeTarget}
                      </div>
                      <div className="text-xs text-muted-foreground sm:hidden">
                        <span className="capitalize">{b.status}</span>,{" "}
                        {formatDateTime(b.createdAt)}
                      </div>
                    </td>
                    <td className="hidden px-4 py-3 text-muted-foreground md:table-cell">
                      {formatBackupBytes(b.sizeBytes)}
                    </td>
                    <td className="hidden px-4 py-3 lg:table-cell">
                      <span className="border border-border bg-muted/50 px-1.5 py-0.5 tk-label text-foreground">
                        {b.storageSource === "s3" ? "S3" : "Local"}
                      </span>
                    </td>
                    <td className="hidden px-4 py-3 text-muted-foreground xl:table-cell">
                      {b.checksum ? (
                        <div className="flex items-center gap-1.5">
                          <span className="text-xs">
                            {b.checksum.replace(/^sha256:/, "").slice(0, 12)}...
                          </span>
                          <button
                            type="button"
                            onClick={() => void handleCopyChecksum(b)}
                            aria-label={`Copy SHA-256 checksum for ${b.filename}`}
                            className="tk-hit text-muted-foreground hover:text-foreground"
                          >
                            {copiedChecksumId === b.id ? (
                              <CheckIcon className="size-3 text-emerald-500" />
                            ) : (
                              <CopyIcon className="size-3" />
                            )}
                          </button>
                        </div>
                      ) : (
                        <span>-</span>
                      )}
                    </td>
                    <td className="hidden px-4 py-3 sm:table-cell">
                      <span
                        className={cn(
                          "inline-flex items-center gap-1.5 border px-2 py-0.5 text-xs font-medium capitalize",
                          statusBadge(b.status)
                        )}
                      >
                        {(b.status === "running" ||
                          b.status === "restoring") && (
                          <CircleNotchIcon className="size-3 animate-spin" />
                        )}
                        <span>{b.status}</span>
                      </span>
                    </td>
                    <td className="hidden px-4 py-3 text-muted-foreground sm:table-cell">
                      {formatDateTime(b.createdAt)}
                    </td>
                    <td className="px-4 py-3 text-right">
                      <div className="flex items-center justify-end gap-1.5">
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          disabled={b.status !== "completed"}
                          onClick={() => setRestoreTarget(b)}
                        >
                          <ArrowCounterClockwiseIcon className="size-3.5" />
                          <span>Restore</span>
                        </Button>
                        <Button
                          type="button"
                          variant="outline"
                          size="icon-sm"
                          onClick={() => setDeleteTarget(b)}
                          aria-label={`Delete backup ${b.filename}`}
                          className="text-rose-500 hover:border-rose-500/50 hover:bg-rose-500/10"
                        >
                          <TrashIcon className="size-3.5" />
                        </Button>
                      </div>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>

      {/* Create / Edit Backup Plan Dialog */}
      <Dialog open={planModalOpen} onOpenChange={setPlanModalOpen}>
        <DialogContent className="max-w-lg">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ArchiveIcon className="size-4 shrink-0 text-primary" />
              <span className="min-w-0 break-words">
                {editingConfig
                  ? "Edit Volume Backup Plan"
                  : "Add Volume Backup Plan"}
              </span>
            </DialogTitle>
            <DialogDescription className="text-xs">
              Configure scheduled and on-demand backups for a persistent volume
              or bind mount.
            </DialogDescription>
          </DialogHeader>

          <form onSubmit={handleSavePlan} className="space-y-4">
            <FieldGroup className="gap-3">
              {mountedVolumes.length > 0 && !editingConfig && (
                <Field>
                  <FieldLabel className="text-xs">
                    Quick Pick From Service Volumes
                  </FieldLabel>
                  <div className="flex flex-wrap gap-1.5">
                    {mountedVolumes.map((vol) => (
                      <Button
                        key={`${vol.type}-${vol.source}-${vol.target}`}
                        type="button"
                        size="sm"
                        variant={
                          volumeSource === vol.source &&
                          volumeTarget === vol.target
                            ? "secondary"
                            : "outline"
                        }
                        onClick={() => {
                          setVolumeType(vol.type)
                          setVolumeSource(vol.source)
                          setVolumeTarget(vol.target)
                        }}
                        className="max-w-full font-mono"
                      >
                        <span className="truncate">
                          {vol.source} &rarr; {vol.target}
                        </span>
                      </Button>
                    ))}
                  </div>
                </Field>
              )}

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                <Field>
                  <FieldLabel htmlFor="vb-type" className="text-xs">
                    Mount Type
                  </FieldLabel>
                  <SearchableSelect
                    id="vb-type"
                    options={[
                      { value: "volume", label: "Docker Volume" },
                      { value: "bind", label: "Bind Mount" },
                    ]}
                    value={volumeType}
                    onChange={(value) =>
                      setVolumeType(value === "bind" ? "bind" : "volume")
                    }
                  />
                </Field>

                <Field className="sm:col-span-2">
                  <FieldLabel htmlFor="vb-source" className="text-xs">
                    Volume Source
                  </FieldLabel>
                  <Input
                    id="vb-source"
                    value={volumeSource}
                    onChange={(e) => setVolumeSource(e.target.value)}
                    placeholder={
                      volumeType === "bind"
                        ? "/var/lib/app/data"
                        : "app-postgres-data"
                    }
                    className="font-mono"
                  />
                </Field>
              </div>

              <Field>
                <FieldLabel htmlFor="vb-target" className="text-xs">
                  Container Mount Target
                </FieldLabel>
                <Input
                  id="vb-target"
                  value={volumeTarget}
                  onChange={(e) => setVolumeTarget(e.target.value)}
                  placeholder="/var/lib/postgresql/data"
                  className="font-mono"
                />
              </Field>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <Field>
                  <FieldLabel htmlFor="vb-cron" className="text-xs">
                    Cron Schedule (UTC)
                  </FieldLabel>
                  <Input
                    id="vb-cron"
                    value={cronSchedule}
                    onChange={(e) => setCronSchedule(e.target.value)}
                    placeholder="0 3 * * *"
                    className="font-mono"
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor="vb-retention" className="text-xs">
                    Retention Count
                  </FieldLabel>
                  <Input
                    id="vb-retention"
                    type="number"
                    min={1}
                    max={365}
                    value={retentionCount}
                    onChange={(e) => setRetentionCount(e.target.value)}
                    className="font-mono"
                  />
                </Field>
              </div>

              <Field>
                <FieldLabel className="text-xs">Destination Storage</FieldLabel>
                <SearchableSelect
                  value={destinationBucketId}
                  onChange={setDestinationBucketId}
                  options={bucketOptions}
                  placeholder="Select S3 bucket or local fallback..."
                />
              </Field>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <Field>
                  <FieldLabel htmlFor="vb-prefix" className="text-xs">
                    S3 Object Prefix (optional)
                  </FieldLabel>
                  <Input
                    id="vb-prefix"
                    value={prefix}
                    onChange={(e) => setPrefix(e.target.value)}
                    placeholder="service/volumes"
                    className="font-mono"
                  />
                </Field>

                <Field>
                  <FieldLabel className="text-xs">Schedule Status</FieldLabel>
                  <div className="flex h-9 items-center justify-between border border-border bg-muted/20 px-3">
                    <span className="font-mono text-xs">
                      {enabled ? "Enabled" : "Paused"}
                    </span>
                    <button
                      type="button"
                      aria-label="Toggle volume backup schedule"
                      onClick={() => setEnabled((prev) => !prev)}
                      className={cn(
                        "relative inline-flex h-5 w-9 shrink-0 cursor-pointer rounded-full border border-input p-px transition-colors",
                        enabled ? "bg-primary" : "bg-muted"
                      )}
                    >
                      <span
                        className={cn(
                          "pointer-events-none inline-block size-4 transform rounded-full transition-transform",
                          enabled
                            ? "translate-x-4 bg-primary-foreground"
                            : "translate-x-0 bg-foreground"
                        )}
                      />
                    </button>
                  </div>
                </Field>
              </div>
            </FieldGroup>

            {formError && (
              <p className="text-xs text-destructive">{formError}</p>
            )}

            <DialogFooter>
              <Button
                type="submit"
                size="sm"
                disabled={
                  createConfigMutation.isPending ||
                  updateConfigMutation.isPending
                }
              >
                {editingConfig ? "Save Changes" : "Create Plan"}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Restore Confirmation Dialog */}
      <Dialog
        open={Boolean(restoreTarget)}
        onOpenChange={(open) => {
          if (!open && !restoreMutation.isPending) setRestoreTarget(null)
        }}
      >
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ArrowCounterClockwiseIcon className="size-4 text-primary" />
              <span>Restore Volume Backup</span>
            </DialogTitle>
            <DialogDescription className="text-xs">
              This will briefly stop the service container, verify the archive
              SHA-256 checksum, restore volume contents, and start the container
              again if it was running. Deployments wait until it ends.
            </DialogDescription>
          </DialogHeader>

          {restoreTarget && (
            <div className="space-y-2 border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-600 dark:text-amber-400">
              <p className="font-semibold">
                Target: {restoreTarget.volumeSource} &rarr;{" "}
                {restoreTarget.volumeTarget}
              </p>
              <p className="font-mono text-xs">
                Archive: {restoreTarget.filename} (
                {formatBackupBytes(restoreTarget.sizeBytes)})
              </p>
              <p className="text-xs">
                Existing files inside this volume will be replaced by the backup
                archive.
              </p>
            </div>
          )}

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={restoreMutation.isPending}
              onClick={() => setRestoreTarget(null)}
            >
              Cancel
            </Button>
            <Button
              type="button"
              size="sm"
              disabled={restoreMutation.isPending}
              onClick={() => void handleConfirmRestore()}
            >
              {restoreMutation.isPending ? (
                <CircleNotchIcon className="size-3.5 animate-spin" />
              ) : (
                <ArrowCounterClockwiseIcon className="size-3.5" />
              )}
              <span>Confirm Restore</span>
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Delete Backup Confirmation Dialog */}
      <Dialog
        open={Boolean(deleteTarget)}
        onOpenChange={(open) => {
          if (!open && !deleteBackupMutation.isPending) setDeleteTarget(null)
        }}
      >
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-rose-500">
              <TrashIcon className="size-4" />
              <span>Delete Volume Backup</span>
            </DialogTitle>
            <DialogDescription className="text-xs">
              Permanently remove this backup archive from storage and history.
            </DialogDescription>
          </DialogHeader>

          {deleteTarget && (
            <div className="border border-border bg-muted/30 p-3 font-mono text-xs">
              {deleteTarget.filename}
            </div>
          )}

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={deleteBackupMutation.isPending}
              onClick={() => setDeleteTarget(null)}
            >
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"
              size="sm"
              disabled={deleteBackupMutation.isPending}
              onClick={() => void handleConfirmDeleteBackup()}
            >
              Delete Backup
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

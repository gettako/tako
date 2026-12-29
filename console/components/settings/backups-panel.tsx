"use client"

import * as React from "react"
import {
  ArchiveIcon,
  ArrowClockwiseIcon,
  ArrowCounterClockwiseIcon,
  CheckIcon,
  CircleNotchIcon,
  CopyIcon,
  DownloadSimpleIcon,
  FileArchiveIcon,
  FloppyDiskIcon,
  PushPinIcon,
  TrashIcon,
  WarningIcon,
} from "@phosphor-icons/react"
import { z } from "zod"

import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { SnapshotEncryptionPanel } from "@/components/settings/snapshot-encryption-panel"
import {
  DeleteSnapshotDialog,
  DownloadSnapshotDialog,
} from "@/components/settings/snapshot-dialogs"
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
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import {
  SearchableSelect,
  SelectOption,
} from "@/components/ui/searchable-select"
import { usePlatformData } from "@/context/platform-data-context"
import {
  useSnapshots,
  useCreateSnapshot,
  usePinSnapshot,
  useRestoreSnapshot,
  useUpdateBackupSchedule,
} from "@/hooks/use-settings"
import { useZodForm } from "@/hooks/use-zod-form"
import { formatBytes } from "@/lib/adapters"
import { copyToClipboard } from "@/lib/clipboard"
import { failureMessage } from "@/lib/failure"
import { snapshotLocation, snapshotOrigin } from "@/lib/snapshots"
import { isValidTime } from "@/lib/validation"
import { ClusterSnapshot, S3BucketConfig, USER_ROLE } from "@/types/platform"

const backupScheduleSchema = z
  .object({
    enabled: z.boolean(),
    frequency: z.enum(["hourly", "daily", "weekly"]),
    timeUtc: z.string().trim(),
    retentionDays: z.string().trim(),
  })
  .superRefine((values, context) => {
    if (
      values.enabled &&
      values.frequency !== "hourly" &&
      !isValidTime(values.timeUtc)
    ) {
      context.addIssue({
        code: "custom",
        path: ["timeUtc"],
        message: "Use a valid 24-hour time in HH:MM format.",
      })
    }

    if (!/^\d+$/.test(values.retentionDays)) {
      context.addIssue({
        code: "custom",
        path: ["retentionDays"],
        message: "Retention must be a number.",
      })
    } else {
      const retention = Number(values.retentionDays)
      if (retention < 1 || retention > 3650) {
        context.addIssue({
          code: "custom",
          path: ["retentionDays"],
          message: "Retention must be between 1 and 3650 days.",
        })
      }
    }
  })

const EMPTY_BUCKETS: S3BucketConfig[] = []

const FREQUENCY_OPTIONS: SelectOption[] = [
  {
    value: "hourly",
    label: "Hourly Rolling",
    description: "Automatic snapshot taken every 60 minutes",
  },
  {
    value: "daily",
    label: "Daily at Scheduled Time",
    description: "Standard daily cluster backup at scheduled UTC time",
  },
  {
    value: "weekly",
    label: "Weekly (Sundays)",
    description: "Weekly snapshot of the SQLite database and service state",
  },
]

export function BackupsPanel() {
  const { settings, settingsQuery, currentUser } = usePlatformData()
  const snapshotsQuery = useSnapshots()
  const { snapshots = [], warning: snapshotsWarning } =
    snapshotsQuery.data ?? {}
  const createSnapshotMutation = useCreateSnapshot()
  const restoreSnapshotMutation = useRestoreSnapshot()
  const updateBackupScheduleMutation = useUpdateBackupSchedule()
  const pinSnapshotMutation = usePinSnapshot()
  const [deleting, setDeleting] = React.useState<ClusterSnapshot | null>(null)
  const [downloading, setDownloading] = React.useState<ClusterSnapshot | null>(
    null
  )
  const isAdmin =
    currentUser.role === USER_ROLE.ADMIN || currentUser.role === USER_ROLE.OWNER

  const s3Buckets = settings.s3Buckets ?? EMPTY_BUCKETS
  // With no bucket a snapshot lives on the disk it protects.
  const localOnlyNote =
    s3Buckets.length === 0
      ? " Snapshots kept on this server protect against mistakes, not against losing the server. Add a bucket under S3 Object Storage to keep a copy elsewhere."
      : ""
  const currentSchedule = settings.backupSchedule || {
    enabled: false,
    frequency: "daily" as const,
    timeUtc: "02:00",
    retentionDays: 30,
  }

  // Schedule Form State
  const [enabled, setEnabled] = React.useState(currentSchedule.enabled)
  const [frequency, setFrequency] = React.useState<
    "hourly" | "daily" | "weekly"
  >(currentSchedule.frequency)
  const [timeUtc, setTimeUtc] = React.useState(currentSchedule.timeUtc)
  const [retentionDays, setRetentionDays] = React.useState(
    String(currentSchedule.retentionDays)
  )
  const { errors, validate, clearError } = useZodForm(backupScheduleSchema)
  const [scheduleSaved, setScheduleSaved] = React.useState(false)

  // Manual Backup State
  const isCreatingSnapshot = createSnapshotMutation.isPending
  const [snapshotSuccess, setSnapshotSuccess] = React.useState(false)

  // Restore Modal State
  const [restoreModalOpen, setRestoreModalOpen] = React.useState(false)
  const [selectedSnapshot, setSelectedSnapshot] =
    React.useState<ClusterSnapshot | null>(null)
  const [confirmText, setConfirmText] = React.useState("")
  const [restoreKey, setRestoreKey] = React.useState("")
  const isRestoring = restoreSnapshotMutation.isPending
  const [copiedChecksum, setCopiedChecksum] = React.useState<string | null>(
    null
  )

  const handleSaveSchedule = (e: React.FormEvent) => {
    e.preventDefault()
    const valid = validate({
      enabled,
      frequency,
      timeUtc,
      retentionDays,
    })
    if (!valid) return

    updateBackupScheduleMutation.mutate(
      {
        enabled,
        frequency,
        timeUtc,
        retentionDays: Number(retentionDays),
      },
      {
        onSuccess: () => {
          void settingsQuery.refetch()
          setScheduleSaved(true)
          setTimeout(() => setScheduleSaved(false), 2000)
        },
      }
    )
  }

  const handleTriggerManualBackup = () =>
    createSnapshotMutation.mutate(undefined, {
      onSuccess: () => {
        setSnapshotSuccess(true)
        setTimeout(() => setSnapshotSuccess(false), 2500)
      },
    })

  const handleOpenRestore = (snap: ClusterSnapshot) => {
    setSelectedSnapshot(snap)
    setConfirmText("")
    restoreSnapshotMutation.reset()
    setRestoreModalOpen(true)
  }

  const handleCloseRestore = () => {
    setRestoreModalOpen(false)
    setRestoreKey("")
    restoreSnapshotMutation.reset()
  }

  const handleConfirmRestore = () => {
    if (!selectedSnapshot || confirmText !== "RESTORE") return
    const identity = selectedSnapshot.encrypted ? restoreKey.trim() : undefined
    if (selectedSnapshot.encrypted && !identity) return
    restoreSnapshotMutation.mutate(
      { snapshotId: selectedSnapshot.id, identity },
      { onSuccess: handleCloseRestore }
    )
  }

  const handleCopyChecksum = async (id: string, checksum: string) => {
    if (await copyToClipboard(checksum)) {
      setCopiedChecksum(id)
      setTimeout(() => setCopiedChecksum(null), 2000)
    }
  }

  return (
    <div className="space-y-6">
      {/* 1. Automated Schedule Configuration */}
      <div className="tk-enter space-y-5 border border-border bg-card p-5 sm:p-6">
        <SettingsSectionHeader
          icon={ArchiveIcon}
          title="Cluster State Backups & Snapshots"
          description={`Snapshots of the master database: nodes, projects, services and metric history.${localOnlyNote}`}
          action={
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={handleTriggerManualBackup}
              disabled={isCreatingSnapshot}
            >
              {isCreatingSnapshot ? (
                <>
                  <CircleNotchIcon className="size-3.5 animate-spin" />
                  <span>Snapshotting...</span>
                </>
              ) : snapshotSuccess ? (
                <>
                  <CheckIcon className="size-3.5 text-emerald-500" />
                  <span>Snapshot created</span>
                </>
              ) : (
                <>
                  <ArrowClockwiseIcon className="size-3.5" />
                  <span>Create Snapshot Now</span>
                </>
              )}
            </Button>
          }
        />

        {createSnapshotMutation.error && (
          <p role="alert" className="text-xs text-destructive">
            {failureMessage("create a snapshot", createSnapshotMutation.error)}
          </p>
        )}

        <form onSubmit={handleSaveSchedule} noValidate className="space-y-4">
          <FieldGroup className="gap-4">
            {/* Enable Automated Backups Toggle */}
            <div className="flex items-center justify-between">
              <div>
                <span className="text-xs font-semibold text-foreground">
                  Automated Cluster State Snapshots
                </span>
                <p className="text-xs text-muted-foreground">
                  Bundle the master database and push it to S3 on a schedule.
                </p>
              </div>
              <Checkbox
                aria-label="Automated Cluster State Snapshots"
                checked={enabled}
                onChange={(e) => setEnabled(e.target.checked)}
              />
            </div>

            <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
              <Field data-invalid={Boolean(errors.frequency)}>
                <FieldLabel className="text-xs">Snapshot Frequency</FieldLabel>
                <SearchableSelect
                  value={frequency}
                  onChange={(val) => {
                    setFrequency(val as "hourly" | "daily" | "weekly")
                    clearError("frequency")
                  }}
                  options={FREQUENCY_OPTIONS}
                  disabled={!enabled}
                  placeholder="Select frequency..."
                />
                <FieldError id="backup-frequency-error" className="text-xs">
                  {errors.frequency}
                </FieldError>
              </Field>

              <Field data-invalid={Boolean(errors.timeUtc)}>
                <FieldLabel className="text-xs">
                  Scheduled Time (UTC)
                </FieldLabel>
                <Input
                  value={timeUtc}
                  onChange={(e) => {
                    setTimeUtc(e.target.value)
                    clearError("timeUtc")
                  }}
                  disabled={!enabled || frequency === "hourly"}
                  placeholder="03:00"
                  aria-invalid={Boolean(errors.timeUtc)}
                  aria-describedby={
                    errors.timeUtc ? "backup-time-error" : undefined
                  }
                  className="font-mono disabled:opacity-50"
                />
                <FieldError id="backup-time-error" className="text-xs">
                  {errors.timeUtc}
                </FieldError>
              </Field>

              <Field data-invalid={Boolean(errors.retentionDays)}>
                <FieldLabel htmlFor="backup-retention" className="text-xs">
                  Keep snapshots for (days)
                </FieldLabel>
                <Input
                  id="backup-retention"
                  type="number"
                  value={retentionDays}
                  onChange={(e) => {
                    setRetentionDays(e.target.value)
                    clearError("retentionDays")
                  }}
                  aria-invalid={Boolean(errors.retentionDays)}
                  aria-describedby={
                    errors.retentionDays ? "backup-retention-error" : undefined
                  }
                  className="font-mono disabled:opacity-50"
                />
                <FieldError id="backup-retention-error" className="text-xs">
                  {errors.retentionDays}
                </FieldError>
              </Field>
            </div>

            <p className="text-xs text-muted-foreground">
              {s3Buckets.length === 0
                ? "Snapshots stay on this server until a bucket is added under S3 Object Storage."
                : "A copy goes to the default S3 bucket. Keep that bucket private."}{" "}
              Older snapshots are deleted from every place they are stored,
              whether or not the schedule is on. The 3 newest and pinned ones
              stay.
            </p>

            {updateBackupScheduleMutation.error && (
              <p role="alert" className="text-xs text-destructive">
                {failureMessage(
                  "save the schedule",
                  updateBackupScheduleMutation.error
                )}
              </p>
            )}

            <div className="flex justify-end pt-2">
              <Button
                type="submit"
                size="sm"
                disabled={updateBackupScheduleMutation.isPending}
              >
                {scheduleSaved ? (
                  <>
                    <CheckIcon className="size-3.5 text-emerald-500" />
                    <span>Schedule Saved</span>
                  </>
                ) : (
                  <>
                    <FloppyDiskIcon className="size-3.5" />
                    <span>Save Snapshot Schedule</span>
                  </>
                )}
              </Button>
            </div>
          </FieldGroup>
        </form>
        {isAdmin && <SnapshotEncryptionPanel />}
      </div>

      {/* 2. Cluster Snapshots History & State Restore */}
      <div className="tk-enter space-y-4 border border-border bg-card p-5 sm:p-6">
        <SettingsSectionHeader
          icon={FileArchiveIcon}
          title="Cluster Snapshots History"
          description={
            snapshots.length === 0
              ? undefined
              : `${snapshots.length} ${snapshots.length === 1 ? "snapshot" : "snapshots"}, ${formatBytes(
                  snapshots.reduce((sum, snap) => sum + snap.sizeBytes, 0)
                )} in total. Kept for ${currentSchedule.retentionDays} days.`
          }
        />

        <LoadError what="snapshots" query={snapshotsQuery} />

        {snapshotsWarning && (
          <p role="alert" className="text-xs text-destructive">
            {snapshotsWarning}
          </p>
        )}

        {pinSnapshotMutation.error && (
          <p role="alert" className="text-xs text-destructive">
            {pinSnapshotMutation.error.message}
          </p>
        )}

        <div
          data-slot="panel-table"
          className="-mx-5 -mb-5 overflow-hidden rounded-b-[inherit] border-t border-border sm:-mx-6 sm:-mb-6"
        >
          <div className="overflow-x-auto">
            <table className="table-bleed w-full text-left font-mono text-xs">
              <thead className="border-b border-border tk-label text-muted-foreground">
                <tr>
                  <th className="px-4 py-2.5 font-semibold">Taken</th>
                  <th className="hidden px-4 py-2.5 font-semibold sm:table-cell">
                    Size
                  </th>
                  <th className="hidden px-4 py-2.5 font-semibold md:table-cell">
                    Stored in
                  </th>
                  <th className="px-4 py-2.5 text-right font-semibold">
                    Actions
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border text-xs">
                {snapshotsQuery.isSuccess &&
                !snapshotsWarning &&
                snapshots.length === 0 ? (
                  <tr>
                    <td
                      colSpan={4}
                      className="px-4 py-8 text-center font-sans text-xs text-muted-foreground"
                    >
                      No backup snapshots found. Click &ldquo;Create Snapshot
                      Now&rdquo; to generate your first backup.
                    </td>
                  </tr>
                ) : (
                  snapshots.map((snap) => (
                    <tr
                      key={snap.id}
                      className="transition-colors hover:bg-muted/20"
                    >
                      <td className="px-4 py-3" title={snap.filename}>
                        <time
                          dateTime={snap.takenAt}
                          className="font-semibold text-foreground"
                        >
                          {new Date(snap.takenAt).toLocaleString()}
                        </time>
                        <p className="mt-0.5 font-sans text-muted-foreground">
                          {[
                            snapshotOrigin(snap),
                            snap.createdAt,
                            snap.encrypted && "Encrypted",
                          ]
                            .filter(Boolean)
                            .join(", ")}
                        </p>
                      </td>

                      <td className="hidden px-4 py-3 whitespace-nowrap text-muted-foreground sm:table-cell">
                        {formatBytes(snap.sizeBytes)}
                      </td>

                      <td className="hidden px-4 py-3 md:table-cell">
                        <span className="font-sans text-muted-foreground">
                          {snapshotLocation(snap)}
                        </span>
                        {snap.s3Error && (
                          <p
                            title={snap.s3Error}
                            className="font-sans text-amber-700 dark:text-amber-500"
                          >
                            S3 upload failed
                          </p>
                        )}
                      </td>

                      <td className="px-4 py-3">
                        {isAdmin && (
                          <div className="flex items-center justify-end sm:gap-1">
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-sm"
                              aria-label={`Copy checksum of ${snap.filename}`}
                              title={
                                copiedChecksum === snap.id
                                  ? "Copied"
                                  : `Copy checksum ${snap.checksum}`
                              }
                              disabled={!snap.checksum}
                              onClick={() =>
                                handleCopyChecksum(snap.id, snap.checksum)
                              }
                              className="text-muted-foreground max-sm:hidden"
                            >
                              {copiedChecksum === snap.id ? (
                                <CheckIcon />
                              ) : (
                                <CopyIcon />
                              )}
                            </Button>
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-sm"
                              aria-pressed={snap.pinned}
                              aria-label={`Pin ${snap.filename}`}
                              title={
                                snap.pinned
                                  ? "Pinned: kept past the retention"
                                  : "Pin, so retention keeps it"
                              }
                              disabled={pinSnapshotMutation.isPending}
                              onClick={() =>
                                pinSnapshotMutation.mutate({
                                  id: snap.id,
                                  pinned: !snap.pinned,
                                })
                              }
                              className={
                                snap.pinned
                                  ? "text-primary"
                                  : "text-muted-foreground"
                              }
                            >
                              <PushPinIcon
                                weight={snap.pinned ? "fill" : "regular"}
                              />
                            </Button>
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-sm"
                              aria-label={`Download ${snap.filename}`}
                              title="Download"
                              disabled={snap.locations.length === 0}
                              onClick={() => setDownloading(snap)}
                              className="text-muted-foreground"
                            >
                              <DownloadSimpleIcon />
                            </Button>
                            <span title={snap.locked || "Delete"}>
                              <Button
                                type="button"
                                variant="ghost"
                                size="icon-sm"
                                aria-label={`Delete ${snap.filename}`}
                                disabled={Boolean(snap.locked)}
                                onClick={() => setDeleting(snap)}
                                className="text-muted-foreground hover:text-destructive"
                              >
                                <TrashIcon />
                              </Button>
                            </span>
                            <Button
                              type="button"
                              variant="outline"
                              size="sm"
                              onClick={() => handleOpenRestore(snap)}
                              className="ml-1 border-amber-500/30 text-amber-700 hover:bg-amber-500/10 dark:text-amber-500"
                            >
                              <ArrowCounterClockwiseIcon className="size-3.5" />
                              <span>Restore</span>
                            </Button>
                          </div>
                        )}
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <DeleteSnapshotDialog
        snapshot={deleting}
        onClose={() => setDeleting(null)}
      />
      <DownloadSnapshotDialog
        snapshot={downloading}
        onClose={() => setDownloading(null)}
      />

      {/* Restore Snapshot Confirmation Modal */}
      <Dialog
        open={restoreModalOpen}
        onOpenChange={(open) => !open && !isRestoring && handleCloseRestore()}
      >
        <DialogContent className="border-amber-500/40 sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-amber-500">
              <WarningIcon className="size-4 shrink-0" />
              <span>Confirm Cluster Snapshot Restore</span>
            </DialogTitle>
            <DialogDescription className="space-y-2 pt-1 text-xs leading-relaxed">
              <p>You are about to restore cluster state from archive:</p>
              <div className="truncate border-t border-border pt-3 font-mono text-xs text-foreground select-all">
                {selectedSnapshot?.filename}
              </div>
              <p className="text-xs font-medium text-destructive">
                Projects, services, users and their passwords go back to this
                snapshot. Later changes are lost.
              </p>
              <p>
                The nodes of this cluster stay as they are. A node removed since
                then only returns, offline, when a restored service was on it.
              </p>
              <p>
                S3, DNS, Git and notification credentials, two-factor secrets
                and passkeys are not in a snapshot. The current ones stay.
              </p>
              <p>
                Everyone is signed out, and unused enrollment tokens stop
                working.
              </p>
              <div className="pt-2">
                <label
                  htmlFor="restore-confirm-input"
                  className="block text-xs text-muted-foreground"
                >
                  Type{" "}
                  <strong className="font-mono text-foreground">RESTORE</strong>{" "}
                  to confirm:
                </label>
                <Input
                  id="restore-confirm-input"
                  type="text"
                  value={confirmText}
                  onChange={(e) => setConfirmText(e.target.value)}
                  placeholder="RESTORE"
                  className="tk-enter mt-1 font-mono"
                />
              </div>
            </DialogDescription>
          </DialogHeader>

          {selectedSnapshot?.encrypted && (
            <Field>
              <FieldLabel htmlFor="restore-private-key">
                Snapshot private key
              </FieldLabel>
              <Input
                id="restore-private-key"
                type="password"
                autoComplete="off"
                spellCheck={false}
                disabled={isRestoring}
                value={restoreKey}
                onChange={(event) => setRestoreKey(event.target.value)}
                className="font-mono"
              />
            </Field>
          )}

          {restoreSnapshotMutation.error && (
            <p role="alert" className="text-xs text-destructive">
              {failureMessage(
                "restore the snapshot",
                restoreSnapshotMutation.error
              )}
            </p>
          )}

          <DialogFooter className="gap-2 pt-2 sm:gap-2.5">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={isRestoring}
              onClick={handleCloseRestore}
            >
              Cancel
            </Button>
            <Button
              type="button"
              size="sm"
              disabled={
                confirmText !== "RESTORE" ||
                isRestoring ||
                (selectedSnapshot?.encrypted && !restoreKey.trim())
              }
              onClick={handleConfirmRestore}
              className="bg-amber-600 text-[var(--tk-panel)] hover:bg-amber-600/90"
            >
              {isRestoring ? (
                <>
                  <CircleNotchIcon className="size-3.5 animate-spin" />
                  <span>Restoring State...</span>
                </>
              ) : (
                <>
                  <ArrowCounterClockwiseIcon className="size-3.5" />
                  <span>Confirm Restore</span>
                </>
              )}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

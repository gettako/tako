"use client"

import * as React from "react"
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  Copy,
  HardDrive,
  Loader2,
  Pencil,
  Plus,
  ShieldCheck,
  Trash2,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { EmptyState } from "@/components/ui/empty-state"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { S3BucketConfig } from "@/types/platform"
import { copyToClipboard } from "@/lib/clipboard"
import { failureMessage } from "@/lib/failure"
import { testS3Bucket } from "@/services/settings.service"
import { cn } from "@/lib/utils"
import { S3BucketModal } from "./s3-bucket-modal"

interface S3StorageSectionProps {
  buckets: S3BucketConfig[]
  onBucketsChange: (buckets: S3BucketConfig[]) => Promise<void>
}

export function S3StorageSection({
  buckets,
  onBucketsChange,
}: S3StorageSectionProps) {
  // Modal states
  const [modalOpen, setModalOpen] = React.useState(false)
  const [editingBucket, setEditingBucket] =
    React.useState<S3BucketConfig | null>(null)

  // Delete confirmation state
  const [deleteTarget, setDeleteTarget] = React.useState<S3BucketConfig | null>(
    null
  )

  const [isSaving, setIsSaving] = React.useState(false)
  const [saveError, setSaveError] = React.useState("")

  // The last test of each bucket since this page opened, by bucket id.
  const [tests, setTests] = React.useState<
    Record<
      string,
      { status: "testing" | "success" | "error"; message: string } | undefined
    >
  >({})

  // Copied indicator: bucketId -> boolean
  const [copiedId, setCopiedId] = React.useState<string | null>(null)

  const defaultBucket = buckets.find((b) => b.isDefault) || buckets[0]
  const countTests = (status: "testing" | "success" | "error") =>
    buckets.filter((b) => tests[b.id]?.status === status).length
  const unreachableCount = countTests("error")
  const reachableCount = countTests("success")

  const handleOpenAdd = () => {
    setEditingBucket(null)
    setModalOpen(true)
  }

  const handleOpenEdit = (bucket: S3BucketConfig) => {
    setEditingBucket(bucket)
    setModalOpen(true)
  }

  /** The first bucket is the default when none is marked. */
  const withDefault = (list: S3BucketConfig[]) =>
    list.some((b) => b.isDefault)
      ? list
      : list.map((b, index) => ({ ...b, isDefault: index === 0 }))

  const handleSaveBucket = async (savedBucket: S3BucketConfig) => {
    const others = savedBucket.isDefault
      ? buckets.map((b) => ({ ...b, isDefault: false }))
      : buckets
    await onBucketsChange(
      withDefault(
        buckets.some((b) => b.id === savedBucket.id)
          ? others.map((b) => (b.id === savedBucket.id ? savedBucket : b))
          : [...others, savedBucket]
      )
    )
    // The test was of the settings before this change.
    setTests((prev) => ({ ...prev, [savedBucket.id]: undefined }))
  }

  const saveList = async (list: S3BucketConfig[]) => {
    setIsSaving(true)
    setSaveError("")
    try {
      await onBucketsChange(list)
      setDeleteTarget(null)
    } catch (error) {
      setSaveError(failureMessage("save the storage buckets", error))
    } finally {
      setIsSaving(false)
    }
  }

  const handleSetDefault = (bucketId: string) =>
    saveList(buckets.map((b) => ({ ...b, isDefault: b.id === bucketId })))

  const handleConfirmDelete = () => {
    if (!deleteTarget) return
    void saveList(withDefault(buckets.filter((b) => b.id !== deleteTarget.id)))
  }

  const openDelete = (bucket: S3BucketConfig | null) => {
    setSaveError("")
    setDeleteTarget(bucket)
  }

  const handleTestConnection = async (bucket: S3BucketConfig) => {
    const show = (status: "testing" | "success" | "error", message = "") =>
      setTests((prev) => ({ ...prev, [bucket.id]: { status, message } }))

    show("testing")
    try {
      const res = await testS3Bucket(bucket)
      show(res.ok ? "success" : "error", res.message)
    } catch (error) {
      show("error", failureMessage("test the bucket", error))
    }
  }

  const handleCopyEndpoint = async (bucket: S3BucketConfig) => {
    if (await copyToClipboard(`${bucket.endpoint}/${bucket.bucket}`)) {
      setCopiedId(bucket.id)
      setTimeout(() => setCopiedId(null), 2000)
    }
  }

  return (
    <div className="space-y-6">
      {/* Tab Header Card */}
      <div className="tk-enter border border-border bg-card p-5 sm:p-6">
        <SettingsSectionHeader
          icon={HardDrive}
          title="S3 & Object Storage Buckets"
          description="S3-compatible buckets for cluster snapshots and volume backups."
          action={
            <Button
              type="button"
              onClick={handleOpenAdd}
              size="sm"
              className="gap-1.5 text-xs"
            >
              <Plus className="size-3.5" />
              <span>Add S3 Bucket</span>
            </Button>
          }
        />

        {/* Quick telemetry summary bar */}
        <div className="mt-5 grid grid-cols-1 gap-3 border-t border-border pt-4 sm:grid-cols-3">
          <div className="border-t border-border pt-3">
            <div className="text-xs font-medium text-muted-foreground">
              Configured Buckets
            </div>
            <div className="mt-1 flex items-baseline gap-1.5 font-mono text-lg font-semibold text-foreground">
              <span>{buckets.length}</span>
              <span className="text-xs font-normal text-muted-foreground">
                targets
              </span>
            </div>
          </div>

          <div className="border-t border-border pt-3">
            <div className="text-xs font-medium text-muted-foreground">
              Primary Target
            </div>
            <div className="mt-1 truncate font-mono text-xs font-semibold text-foreground">
              {defaultBucket ? defaultBucket.name : "None"}
            </div>
          </div>

          <div className="border-t border-border pt-3">
            <div className="text-xs font-medium text-muted-foreground">
              Global Health
            </div>
            {buckets.length === 0 ? (
              <div className="mt-1 flex items-center gap-1.5 font-mono text-xs font-semibold text-muted-foreground">
                <span className="size-1.5 bg-muted-foreground/50" />
                <span>Unconfigured</span>
              </div>
            ) : unreachableCount > 0 ? (
              <div className="mt-1 flex items-center gap-1.5 font-mono text-xs font-semibold text-destructive">
                <span className="size-1.5 animate-pulse bg-destructive" />
                <span>{unreachableCount} Unreachable</span>
              </div>
            ) : countTests("testing") > 0 ? (
              <div className="mt-1 flex items-center gap-1.5 font-mono text-xs font-semibold text-amber-600 dark:text-amber-400">
                <span className="size-1.5 animate-pulse bg-amber-500" />
                <span>Checking...</span>
              </div>
            ) : (
              <div className="mt-1 font-mono text-xs font-semibold text-foreground">
                {[
                  reachableCount > 0 && `${reachableCount} reachable`,
                  reachableCount < buckets.length &&
                    `${buckets.length - reachableCount} not tested`,
                ]
                  .filter(Boolean)
                  .join(", ")}
              </div>
            )}
          </div>
        </div>
      </div>

      {/* Buckets List or Empty State */}
      {buckets.length === 0 ? (
        <EmptyState
          icon={HardDrive}
          title="No S3 Storage Buckets Configured"
          description="Add an S3-compatible bucket to store cluster snapshots and volume backups in it."
          actionLabel="Add First S3 Bucket"
          onAction={handleOpenAdd}
        />
      ) : (
        <div className="space-y-4">
          <div className="flex items-center justify-between px-1">
            <span className="text-xs font-medium text-muted-foreground">
              Storage Buckets ({buckets.length})
            </span>
            <span className="text-xs text-muted-foreground">
              Cluster snapshots are uploaded to the default storage target
            </span>
          </div>

          {saveError && !deleteTarget && (
            <p role="alert" className="text-xs text-destructive">
              {saveError}
            </p>
          )}

          <div className="grid grid-cols-1 gap-4">
            {buckets.map((b) => {
              const test = tests[b.id]
              const currentTest = test?.status

              return (
                <div
                  key={b.id}
                  className={cn(
                    "tk-enter relative flex flex-col justify-between border bg-card p-4 transition-all sm:p-5",
                    b.isDefault
                      ? "border-border ring-1 ring-border"
                      : "border-border hover:border-border/80"
                  )}
                >
                  <div>
                    {/* Top Header Row */}
                    <div className="flex flex-wrap items-start justify-between gap-2 border-b border-border/60 pb-3">
                      <div className="flex items-center gap-2.5">
                        <div
                          className={cn(
                            "flex size-8 items-center justify-center",
                            b.isDefault
                              ? "bg-muted text-primary"
                              : "bg-muted text-muted-foreground"
                          )}
                        >
                          <HardDrive className="size-4" />
                        </div>

                        <div>
                          <div className="flex flex-wrap items-center gap-2">
                            <h3 className="text-sm font-semibold text-foreground">
                              {b.name}
                            </h3>

                            {b.isDefault && (
                              <span className="inline-flex items-center gap-1 border border-border bg-muted px-1.5 py-0.5 text-xs font-semibold text-primary">
                                <ShieldCheck className="size-3" />
                                <span>Default Target</span>
                              </span>
                            )}
                          </div>

                          <div className="mt-0.5 flex items-center gap-2 font-mono text-xs text-muted-foreground">
                            <span>{b.bucket}</span>
                            <span>•</span>
                            <span>{b.region}</span>
                          </div>
                        </div>
                      </div>

                      {/* Right Status Badge */}
                      <div className="flex items-center gap-2">
                        {currentTest === "testing" ? (
                          <span className="inline-flex items-center gap-1 border border-muted bg-muted/40 px-2 py-0.5 font-mono text-xs text-muted-foreground">
                            <Loader2 className="size-3 animate-spin text-primary" />
                            <span>Testing connection...</span>
                          </span>
                        ) : currentTest === "success" ? (
                          <span className="inline-flex items-center gap-1 border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 font-mono text-xs text-emerald-600 dark:text-emerald-400">
                            <Check className="size-3 text-emerald-500" />
                            <span>Reachable</span>
                          </span>
                        ) : currentTest === "error" ? (
                          <span className="inline-flex items-center gap-1 border border-destructive/30 bg-destructive/10 px-2 py-0.5 font-mono text-xs text-destructive">
                            <AlertTriangle className="size-3" />
                            <span>Test failed</span>
                          </span>
                        ) : (
                          <span className="inline-flex items-center gap-1.5 border border-border bg-muted px-2 py-0.5 font-mono text-xs text-muted-foreground">
                            <span className="size-1.5 bg-muted-foreground/50" />
                            <span>Not tested</span>
                          </span>
                        )}
                      </div>
                    </div>

                    {test?.message && (
                      <p
                        role={currentTest === "error" ? "alert" : "status"}
                        className={cn(
                          "mt-3 text-xs",
                          currentTest === "error"
                            ? "text-destructive"
                            : "text-muted-foreground"
                        )}
                      >
                        {test.message}
                      </p>
                    )}

                    {/* Metadata Technical Specs Grid */}
                    <div className="mt-3.5 grid grid-cols-1 gap-2.5 font-mono text-xs sm:grid-cols-2 md:grid-cols-4">
                      <div className="border-t border-border pt-3">
                        <span className="block font-sans text-xs text-muted-foreground">
                          Endpoint
                        </span>
                        <div className="mt-0.5 flex items-center justify-between gap-1">
                          <span
                            className="truncate text-foreground"
                            title={b.endpoint}
                          >
                            {b.endpoint}
                          </span>
                          <button
                            type="button"
                            onClick={() => handleCopyEndpoint(b)}
                            className="shrink-0 text-muted-foreground hover:text-foreground"
                            title={
                              copiedId === b.id
                                ? "Copied bucket URL"
                                : "Copy full bucket URL"
                            }
                            aria-label={
                              copiedId === b.id
                                ? "Copied bucket URL"
                                : "Copy full bucket URL"
                            }
                          >
                            {copiedId === b.id ? (
                              <Check className="size-3 text-emerald-500" />
                            ) : (
                              <Copy className="size-3" />
                            )}
                          </button>
                        </div>
                      </div>

                      <div className="border-t border-border pt-3">
                        <span className="block font-sans text-xs text-muted-foreground">
                          Target Bucket
                        </span>
                        <div className="mt-0.5 truncate text-foreground">
                          {b.bucket}
                        </div>
                      </div>

                      <div className="border-t border-border pt-3">
                        <span className="block font-sans text-xs text-muted-foreground">
                          Access Key
                        </span>
                        <div className="mt-0.5 truncate text-foreground">
                          {b.accessKey
                            ? `${b.accessKey.substring(0, 8)}••••••••`
                            : "Not configured"}
                        </div>
                      </div>

                      <div className="border-t border-border pt-3">
                        <span className="block font-sans text-xs text-muted-foreground">
                          URL Addressing Style
                        </span>
                        <div className="mt-0.5 text-foreground">
                          {b.forcePathStyle ? (
                            <span className="text-amber-600 dark:text-amber-400">
                              Path-Style (MinIO)
                            </span>
                          ) : (
                            <span>Virtual-Hosted</span>
                          )}
                        </div>
                      </div>
                    </div>
                  </div>

                  {/* Actions Footer */}
                  <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-border/60 pt-3">
                    <div className="flex items-center gap-2">
                      <Button
                        type="button"
                        variant="outline"
                        size="xs"
                        onClick={() => handleTestConnection(b)}
                        disabled={currentTest === "testing"}
                        className="gap-1.5 text-xs"
                      >
                        {currentTest === "testing" ? (
                          <>
                            <Loader2 className="size-3 animate-spin" />
                            <span>Testing...</span>
                          </>
                        ) : (
                          <>
                            <CheckCircle2 className="size-3" />
                            <span>Test Connection</span>
                          </>
                        )}
                      </Button>

                      {!b.isDefault && (
                        <Button
                          type="button"
                          variant="ghost"
                          size="xs"
                          disabled={isSaving}
                          onClick={() => handleSetDefault(b.id)}
                          className="text-xs text-muted-foreground hover:text-foreground"
                        >
                          Set as Default
                        </Button>
                      )}
                    </div>

                    <div className="flex items-center gap-1.5">
                      <Button
                        type="button"
                        variant="outline"
                        size="xs"
                        onClick={() => handleOpenEdit(b)}
                        className="gap-1.5 text-xs"
                      >
                        <Pencil className="size-3" />
                        <span>Edit</span>
                      </Button>

                      <Button
                        type="button"
                        variant="ghost"
                        size="xs"
                        onClick={() => openDelete(b)}
                        className="text-xs text-destructive hover:bg-destructive/10 hover:text-destructive"
                        title="Remove bucket"
                      >
                        <Trash2 className="size-3" />
                        <span className="hidden sm:inline">Delete</span>
                      </Button>
                    </div>
                  </div>
                </div>
              )
            })}
          </div>
        </div>
      )}

      {/* S3 Bucket Form Modal */}
      <S3BucketModal
        open={modalOpen}
        onOpenChange={setModalOpen}
        bucket={editingBucket}
        onSave={handleSaveBucket}
        existingCount={buckets.length}
      />

      {/* Delete Confirmation Modal */}
      <Dialog
        open={!!deleteTarget}
        onOpenChange={(open) => !open && openDelete(null)}
      >
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <div className="flex items-center gap-2">
              <div className="flex size-7 items-center justify-center bg-destructive/10 text-destructive">
                <AlertTriangle className="size-4" />
              </div>
              <DialogTitle className="text-base font-semibold text-destructive">
                Remove S3 Storage Bucket
              </DialogTitle>
            </div>
            <DialogDescription className="text-xs text-muted-foreground">
              Are you sure you want to remove this storage bucket destination?
            </DialogDescription>
          </DialogHeader>

          {deleteTarget && (
            <div className="space-y-3 py-2 text-xs">
              <div className="border-t border-border pt-3 font-mono">
                <div className="font-semibold text-foreground">
                  {deleteTarget.name}
                </div>
                <div className="mt-1 text-xs text-muted-foreground">
                  {deleteTarget.endpoint}/{deleteTarget.bucket}
                </div>
              </div>

              {deleteTarget.isDefault && buckets.length > 1 && (
                <div className="border border-amber-500/30 bg-amber-500/10 p-2.5 text-xs text-amber-600 dark:text-amber-400">
                  Note: This is currently the default target. Another bucket
                  will automatically become the default storage target.
                </div>
              )}
            </div>
          )}

          {saveError && (
            <p role="alert" className="text-xs text-destructive">
              {saveError}
            </p>
          )}

          <DialogFooter className="gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => openDelete(null)}
              className="text-xs"
            >
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"
              size="sm"
              disabled={isSaving}
              onClick={handleConfirmDelete}
              className="gap-1.5 text-xs"
            >
              <Trash2 className="size-3.5" />
              <span>Remove Bucket</span>
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

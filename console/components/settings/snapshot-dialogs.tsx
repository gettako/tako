"use client"

import * as React from "react"
import {
  CircleNotchIcon,
  DownloadSimpleIcon,
  KeyIcon,
  TrashIcon,
} from "@phosphor-icons/react"

import { Button, buttonVariants } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { useDeleteSnapshot } from "@/hooks/use-settings"
import { formatBytes } from "@/lib/adapters"
import { API_BASE } from "@/lib/api"
import { snapshotLocation } from "@/lib/snapshots"
import type { ClusterSnapshot } from "@/types/platform"

interface SnapshotDialogProps {
  snapshot: ClusterSnapshot | null
  onClose: () => void
}

export function DeleteSnapshotDialog({
  snapshot,
  onClose,
}: SnapshotDialogProps) {
  const deleteSnapshot = useDeleteSnapshot()

  const close = () => {
    deleteSnapshot.reset()
    onClose()
  }

  return (
    <Dialog open={snapshot !== null} onOpenChange={(open) => !open && close()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2 text-destructive">
            <TrashIcon className="size-4 shrink-0" />
            <span className="min-w-0 break-words">Delete this snapshot?</span>
          </DialogTitle>
          <DialogDescription>
            Every copy is deleted and cannot be brought back.
          </DialogDescription>
        </DialogHeader>
        {snapshot && (
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-xs">
            <dt className="text-muted-foreground">File</dt>
            <dd className="font-mono break-all">{snapshot.filename}</dd>
            <dt className="text-muted-foreground">Taken</dt>
            <dd>{new Date(snapshot.takenAt).toLocaleString()}</dd>
            <dt className="text-muted-foreground">Size</dt>
            <dd>{formatBytes(snapshot.sizeBytes)}</dd>
            <dt className="text-muted-foreground">Stored in</dt>
            <dd>{snapshotLocation(snapshot)}</dd>
          </dl>
        )}
        {deleteSnapshot.error && (
          <p role="alert" className="text-xs text-destructive">
            {deleteSnapshot.error.message}
          </p>
        )}
        <DialogFooter>
          <Button variant="outline" size="sm" onClick={close}>
            Cancel
          </Button>
          <Button
            variant="destructive"
            size="sm"
            disabled={deleteSnapshot.isPending}
            onClick={() =>
              snapshot &&
              deleteSnapshot.mutate(snapshot.id, { onSuccess: close })
            }
          >
            {deleteSnapshot.isPending ? (
              <CircleNotchIcon className="animate-spin" />
            ) : (
              <TrashIcon />
            )}
            Delete snapshot
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function DownloadSnapshotDialog({
  snapshot,
  onClose,
}: SnapshotDialogProps) {
  return (
    <Dialog
      open={snapshot !== null}
      onOpenChange={(open) => !open && onClose()}
    >
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <KeyIcon className="size-4 shrink-0 text-primary" />
            <span className="min-w-0 break-words">
              {snapshot?.encrypted
                ? "Download encrypted snapshot"
                : "Store this file like a password"}
            </span>
          </DialogTitle>
          <DialogDescription>
            {snapshot?.encrypted
              ? "Keep the private key for this snapshot to restore it later."
              : "This unencrypted archive contains service settings, user accounts and other variables. Secret variables stay encrypted."}
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" size="sm" onClick={onClose}>
            Cancel
          </Button>
          {snapshot && (
            <a
              href={`${API_BASE}/backups/snapshots/${encodeURIComponent(snapshot.id)}/download`}
              download={snapshot.filename}
              onClick={onClose}
              className={buttonVariants({ size: "sm" })}
            >
              <DownloadSimpleIcon />
              Download {formatBytes(snapshot.sizeBytes)}
            </a>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

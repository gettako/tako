"use client"

import * as React from "react"
import { Field, FieldLabel } from "@/components/ui/field"
import { ArrowCounterClockwiseIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import { Segmented } from "@/components/ui/segmented"
import {
  useRestoreServiceBackup,
  useServiceRestoreTarget,
} from "@/hooks/use-services"
import { formatDateTime } from "@/lib/adapters"
import type { ProjectService, ServiceBackupRun } from "@/types/platform"

/** Names what a restore replaces, and starts it once the service name is typed. */
export function RestoreBackupDialog({
  service,
  backup,
  onClose,
}: {
  service: ProjectService
  backup: ServiceBackupRun
  onClose: () => void
}) {
  const [into, setInto] = React.useState<"same" | "new">("same")
  const [typed, setTyped] = React.useState("")
  const typedId = React.useId()
  const targetQuery = useServiceRestoreTarget(service.id, backup.id)
  const restore = useRestoreServiceBackup(service.id)
  const target = targetQuery.data
  const same = into === "same"

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    if (!target) return
    restore.mutate(
      {
        backupId: backup.id,
        into: same
          ? { into, service: target.service, database: target.database }
          : { into },
      },
      { onSuccess: onClose }
    )
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <form onSubmit={handleSubmit} className="space-y-4">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ArrowCounterClockwiseIcon className="size-4 shrink-0 text-primary" />
              <span className="min-w-0">
                Restore the backup of {formatDateTime(backup.startedAt)}
              </span>
            </DialogTitle>
            <DialogDescription>
              {!target ? (
                targetQuery.error ? (
                  "This backup cannot be restored."
                ) : (
                  "Reading the backup..."
                )
              ) : same ? (
                <>
                  This overwrites{" "}
                  {target.database ? (
                    <>
                      the database{" "}
                      <strong className="text-foreground">
                        {target.database}
                      </strong>
                    </>
                  ) : (
                    <strong className="text-foreground">all data</strong>
                  )}{" "}
                  of{" "}
                  <strong className="text-foreground">{target.service}</strong>.
                  Changes made after the backup are lost.
                </>
              ) : (
                <>
                  This creates{" "}
                  <strong className="text-foreground">
                    {target.service} restored
                  </strong>{" "}
                  with the image and variables of {target.service} and puts the
                  backup into it. {target.service} is not touched.
                </>
              )}
            </DialogDescription>
          </DialogHeader>

          <LoadError what="the backup" query={targetQuery} />

          {target?.newService && (
            <Segmented
              label="Restore into"
              options={[
                { id: "same", label: "This service" },
                { id: "new", label: "New service" },
              ]}
              value={into}
              onChange={setInto}
              disabled={restore.isPending}
            />
          )}

          {target && same && (
            <Field>
              <FieldLabel htmlFor={typedId} className="text-xs">
                Type the service name to confirm
              </FieldLabel>
              <Input
                id={typedId}
                value={typed}
                onChange={(e) => setTyped(e.target.value)}
                placeholder={target.service}
                autoComplete="off"
                disabled={restore.isPending}
                className="font-mono"
              />
            </Field>
          )}

          {restore.error && (
            <p role="alert" className="text-xs wrap-anywhere text-destructive">
              {restore.error.message}
            </p>
          )}

          <DialogFooter>
            <Button
              type="button"
              variant="outline"

              className="max-sm:min-h-11"
              onClick={onClose}
            >
              Cancel
            </Button>
            <Button
              type="submit"
              variant={same ? "destructive" : "default"}

              className="max-sm:min-h-11"
              disabled={
                !target ||
                restore.isPending ||
                (same && typed !== target.service)
              }
            >
              {restore.isPending
                ? "Starting..."
                : same
                  ? "Overwrite and Restore"
                  : "Create and Restore"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

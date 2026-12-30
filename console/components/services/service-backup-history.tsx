"use client"

import * as React from "react"
import Link from "next/link"
import {
  ArrowCounterClockwiseIcon,
  CheckCircleIcon,
  CircleNotchIcon,
  WarningIcon,
} from "@phosphor-icons/react"

import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { RestoreBackupDialog } from "@/components/services/restore-backup-dialog"
import { Button } from "@/components/ui/button"
import { LoadError } from "@/components/ui/load-error"
import { usePlatformData } from "@/context/platform-data-context"
import { useServiceBackupHistory } from "@/hooks/use-services"
import { formatBytes, formatDateTime } from "@/lib/adapters"
import type {
  ProjectService,
  ServiceBackupRun,
  ServiceRestore,
} from "@/types/platform"

const FIRST_ROWS = 10

/** The backups that exist of a database, and how the last restore went. */
export function ServiceBackupHistory({ service }: { service: ProjectService }) {
  const query = useServiceBackupHistory(service.id)
  const buckets = usePlatformData().settings.s3Buckets ?? []
  const [chosen, setChosen] = React.useState<ServiceBackupRun | null>(null)
  const [showAll, setShowAll] = React.useState(false)
  const { backups = [], restores = [] } = query.data ?? {}

  if (!query.error && backups.length === 0 && restores.length === 0) return null

  const running = restores.some((r) => r.status === "running")
  const where = (b: ServiceBackupRun) =>
    b.bucketId
      ? (buckets.find(({ id }) => id === b.bucketId)?.name ?? "S3")
      : "Local disk"

  return (
    <div className="tk-enter mt-6 space-y-6 border border-border bg-card p-5 sm:p-6">
      <SettingsSectionHeader title="Backups" />
      <LoadError what="the backups" query={query} />
      {restores[0] && <RestoreState restore={restores[0]} service={service} />}

      {backups.length > 0 && (
        <div
          data-slot="panel-table"
          className="-mx-5 -mb-5 overflow-hidden rounded-b-[inherit] border-t border-border sm:-mx-6 sm:-mb-6"
        >
          <table className="table-bleed w-full text-left text-xs">
            <thead className="border-b border-border tk-label text-muted-foreground">
              <tr>
                <th className="px-3 py-3 font-medium">Taken</th>
                <th className="hidden px-3 py-3 font-medium sm:table-cell">
                  Size
                </th>
                <th className="hidden px-3 py-3 font-medium sm:table-cell">
                  Stored on
                </th>
                <th className="px-3 py-3">
                  <span className="sr-only">Restore</span>
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border/60">
              {(showAll ? backups : backups.slice(0, FIRST_ROWS)).map((b) => (
                <tr key={b.id}>
                  <td className="px-3 py-3 text-foreground">
                    {formatDateTime(b.startedAt)}
                    {b.status === "failed" && (
                      <p className="mt-0.5 wrap-anywhere text-destructive">
                        Failed: {b.error}
                      </p>
                    )}
                  </td>
                  <td className="hidden px-3 py-3 text-muted-foreground sm:table-cell">
                    {b.status === "completed" && formatBytes(b.sizeBytes)}
                  </td>
                  <td className="hidden px-3 py-3 text-muted-foreground sm:table-cell">
                    {b.status === "completed" && where(b)}
                  </td>
                  <td className="px-3 py-3 text-right">
                    {b.status === "running" ? (
                      <span className="text-muted-foreground">Running</span>
                    ) : (
                      b.status === "completed" && (
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-sm"
                          title="Restore"
                          aria-label="Restore"
                          className="text-muted-foreground"
                          disabled={running}
                          onClick={() => setChosen(b)}
                        >
                          <ArrowCounterClockwiseIcon />
                        </Button>
                      )
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {!showAll && backups.length > FIRST_ROWS && (
            <div className="border-t border-border/60 p-3 text-center">
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => setShowAll(true)}
              >
                Show All {backups.length}
              </Button>
            </div>
          )}
        </div>
      )}

      {chosen && (
        <RestoreBackupDialog
          service={service}
          backup={chosen}
          onClose={() => setChosen(null)}
        />
      )}
    </div>
  )
}

function RestoreState({
  restore,
  service,
}: {
  restore: ServiceRestore
  service: ProjectService
}) {
  const into =
    restore.serviceId === service.id ? (
      restore.serviceName
    ) : (
      <Link
        href={`/projects/${service.projectId}/services/${restore.serviceId}`}
        className="underline underline-offset-2"
      >
        {restore.serviceName}
      </Link>
    )

  if (restore.status === "failed") {
    return (
      <div
        role="alert"
        className="flex gap-2 border border-destructive/30 bg-destructive/10 p-3 text-xs text-destructive"
      >
        <WarningIcon className="size-4 shrink-0" />
        <div className="min-w-0 space-y-1">
          <p className="font-medium">
            The restore into {into} failed, {formatDateTime(restore.startedAt)}
          </p>
          <p className="wrap-anywhere">{restore.error}</p>
        </div>
      </div>
    )
  }
  return (
    <output className="flex items-center gap-2 border border-border bg-muted/30 p-3 text-xs text-foreground">
      {restore.status === "running" ? (
        <>
          <CircleNotchIcon className="size-4 shrink-0 animate-spin text-primary" />
          <span className="min-w-0">
            Restoring into {into}: {restore.step}
          </span>
        </>
      ) : (
        <>
          <CheckCircleIcon className="text-success size-4 shrink-0" />
          <span className="min-w-0">
            Restored into {into}, {formatDateTime(restore.completedAt)}
          </span>
        </>
      )}
    </output>
  )
}

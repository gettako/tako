"use client"

import type * as React from "react"
import Link from "next/link"

import { useBackupStatus } from "@/hooks/use-settings"
import type { ApiBackupHealth } from "@/lib/api"
import { describeBackup, sortBackups } from "@/lib/backup-status"
import { snapshotLocation } from "@/lib/snapshots"

// Problems sort first and are always shown; this only limits the healthy rest.
const HEALTHY_PREVIEW_COUNT = 5

function BackupRow({
  name,
  health,
}: {
  name: React.ReactNode
  health: ApiBackupHealth
}) {
  const { age, problem } = describeBackup(health)
  return (
    <li className="space-y-0.5 py-2.5 text-sm">
      <div className="flex items-baseline justify-between gap-3">
        <span className="min-w-0 truncate font-medium text-foreground">
          {name}
        </span>
        <time
          dateTime={health.lastSuccessAt}
          title={
            health.lastSuccessAt &&
            new Date(health.lastSuccessAt).toLocaleString()
          }
          className="shrink-0 text-muted-foreground tabular-nums"
        >
          {age}
        </time>
      </div>
      <div className="flex items-baseline justify-between gap-3 text-xs">
        <span
          title={health.error}
          className="text-amber-700 dark:text-amber-500"
        >
          {problem}
        </span>
        {health.locations && (
          <span className="shrink-0 text-muted-foreground">
            {snapshotLocation({ locations: health.locations })}
          </span>
        )}
      </div>
    </li>
  )
}

export function BackupsCard() {
  const { data, isPending } = useBackupStatus()

  const services = sortBackups(data?.services ?? [])
  const problems = services.filter((s) => describeBackup(s).problem).length
  const shown = services.slice(0, problems + HEALTHY_PREVIEW_COUNT)

  return (
    <section
      aria-labelledby="backups-heading"
      className="tk-enter border border-border bg-card"
    >
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 border-b border-border px-4 py-3">
        <h2
          id="backups-heading"
          className="text-sm font-semibold text-foreground"
        >
          Backups
        </h2>
        <Link
          href="/settings#backups"
          className="py-1 text-sm font-medium text-foreground underline underline-offset-4"
        >
          Settings
        </Link>
      </div>
      {data ? (
        <>
          {!data.snapshot.scheduled && (
            <p className="border-b border-border px-4 py-2.5 text-sm text-amber-700 dark:text-amber-500">
              No backup schedule is set for this cluster.
            </p>
          )}
          <ul className="divide-y divide-border px-4">
            <BackupRow name="Cluster snapshot" health={data.snapshot} />
            {shown.map((service) => (
              <BackupRow
                key={service.serviceId}
                name={
                  <Link
                    href={`/projects/${service.projectId}/services/${service.serviceId}`}
                    className="hover:underline"
                  >
                    {service.serviceName}
                  </Link>
                }
                health={service}
              />
            ))}
          </ul>
          {services.length > shown.length && (
            <p className="border-t border-border px-4 py-2.5 text-xs text-muted-foreground">
              {services.length - shown.length} more, all up to date
            </p>
          )}
        </>
      ) : (
        <p className="px-4 py-3 text-sm text-muted-foreground">
          {isPending ? "Loading..." : "The backup status could not be read."}
        </p>
      )}
    </section>
  )
}

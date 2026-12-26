"use client"

import type * as React from "react"
import Link from "next/link"

import { useBackupStatus } from "@/hooks/use-settings"
import type { ApiBackupHealth } from "@/lib/api"
import { describeBackup, sortBackups } from "@/lib/backup-status"

const PROBLEM_COUNT = 3

function Backup({
  name,
  health,
}: {
  name: React.ReactNode
  health: ApiBackupHealth
}) {
  const { age, problem } = describeBackup(health)
  return (
    <li className="flex min-w-0 flex-wrap gap-x-2">
      <span className="font-medium break-words text-foreground">{name}</span>
      <time
        dateTime={health.lastSuccessAt}
        title={
          health.lastSuccessAt &&
          new Date(health.lastSuccessAt).toLocaleString()
        }
        className="text-muted-foreground tabular-nums"
      >
        {age}
      </time>
      {problem && (
        <span
          title={health.error}
          className="text-amber-700 dark:text-amber-500"
        >
          {problem}
        </span>
      )}
    </li>
  )
}

/** The cluster snapshot and what is wrong. Backups that are fine are only counted. */
export function BackupsBar() {
  const { data, isPending } = useBackupStatus()

  const services = sortBackups(data?.services ?? [])
  const problems = services.filter((s) => describeBackup(s).problem)
  const healthy = services.filter((s) => s.state === "ok").length
  const without = services.length - problems.length - healthy

  return (
    <section
      aria-labelledby="backups-heading"
      className="tk-enter flex flex-wrap items-baseline gap-x-6 gap-y-2 rounded-xl border border-border bg-card px-4 py-3 text-sm sm:px-5"
    >
      <h2 id="backups-heading" className="font-medium text-foreground">
        Backups
      </h2>
      {data ? (
        <ul className="order-last flex min-w-0 basis-full flex-wrap gap-x-6 gap-y-1 text-xs leading-5 sm:order-none sm:flex-1 sm:basis-0">
          {!data.snapshot.scheduled && (
            <li className="text-amber-700 dark:text-amber-500">
              No backup schedule is set for this cluster.
            </li>
          )}
          <Backup name="Cluster snapshot" health={data.snapshot} />
          {problems.slice(0, PROBLEM_COUNT).map((service) => (
            <Backup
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
          {problems.length > PROBLEM_COUNT && (
            <li className="text-amber-700 dark:text-amber-500">
              {problems.length - PROBLEM_COUNT} more with a problem
            </li>
          )}
          {healthy > 0 && (
            <li className="text-muted-foreground">
              {healthy} {healthy === 1 ? "service" : "services"} up to date
            </li>
          )}
          {without > 0 && (
            <li className="text-muted-foreground">
              {without} {without === 1 ? "service" : "services"} never backed up
            </li>
          )}
        </ul>
      ) : (
        <p className="flex-1 text-xs text-muted-foreground">
          {isPending ? "Loading..." : "The backup status could not be read."}
        </p>
      )}
      <Link
        href="/settings#backups"
        className="ml-auto font-medium text-foreground underline underline-offset-4"
      >
        Settings
      </Link>
    </section>
  )
}

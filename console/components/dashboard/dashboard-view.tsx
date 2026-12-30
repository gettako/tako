"use client"

import * as React from "react"
import type { Route } from "next"
import Link from "next/link"
import { HardDrivesIcon, PlusIcon } from "@phosphor-icons/react"

import { BackupsBar } from "@/components/dashboard/backups-bar"
import { Timeline, TimelineItem } from "@/components/ui/timeline"
import { SetupCard } from "@/components/dashboard/setup-card"
import { NodeCard } from "@/components/nodes/node-card"
import { Meter } from "@/components/nodes/node-load"
import { AddNodeDialog } from "@/components/nodes/add-node-dialog"
import { CreateProjectDialog } from "@/components/projects/create-project-dialog"
import { Button } from "@/components/ui/button"
import { EmptyState } from "@/components/ui/empty-state"
import { usePlatformData } from "@/context/platform-data-context"
import { useAuditLogs } from "@/hooks/use-audit"
import { useBackupStatus } from "@/hooks/use-settings"
import { hasBackupProblem } from "@/lib/backup-status"
import {
  auditActionLabel,
  formatDateTime,
  sortNodes,
  sumTotalMemoryGb,
} from "@/lib/adapters"
import { CERTIFICATE_TONE_CLASS, describeCertificate } from "@/lib/certificate"
import { HEALTH_META, isTrouble } from "@/lib/health-history"
import { hasFailingContainer } from "@/lib/service-status"
import { cn } from "@/lib/utils"
import {
  NODE_STATUS,
  SERVICE_STATUS,
  USER_ROLE,
  type ProjectService,
} from "@/types/platform"

const FLEET_PREVIEW_COUNT = 4
const ACTIVITY_COUNT = 20

const CARD = "border border-border bg-card tk-enter"
const CARD_HEAD =
  "flex flex-wrap items-center justify-between gap-x-4 gap-y-2 border-b border-border px-4 py-3"

const ROW_HEAD = "flex h-7 items-center justify-between gap-4"

function formatRelativeTime(timestamp: string): string {
  try {
    const diffMs = Date.now() - new Date(timestamp).getTime()
    if (Number.isNaN(diffMs)) return formatDateTime(timestamp)
    if (diffMs < 0) return "just now"
    const diffSec = Math.floor(diffMs / 1000)
    if (diffSec < 60) return "just now"
    const diffMin = Math.floor(diffSec / 60)
    if (diffMin < 60) return `${diffMin}m ago`
    const diffHours = Math.floor(diffMin / 60)
    if (diffHours < 24) return `${diffHours}h ago`
    const diffDays = Math.floor(diffHours / 24)
    return `${diffDays}d ago`
  } catch {
    return formatDateTime(timestamp)
  }
}

function plural(count: number, noun: string): string {
  return `${count} ${noun}${count === 1 ? "" : "s"}`
}

function Metric({
  href,
  label,
  value,
  total,
  note,
  meterPercent,
  className,
}: {
  href: Route
  label: string
  value: string
  total?: string
  note: string
  meterPercent?: number
  className?: string
}) {
  return (
    <Link
      href={href}
      className={cn(
        "flex min-w-0 flex-col gap-1.5 rounded-none px-4 py-4 transition-colors outline-none hover:bg-muted focus-visible:bg-muted sm:px-5",
        className
      )}
    >
      <span className="text-xs text-muted-foreground">{label}</span>
      <span className="font-heading text-2xl font-medium text-foreground tabular-nums">
        {value}
        {total && (
          <span className="text-base text-muted-foreground">/{total}</span>
        )}
      </span>
      {meterPercent !== undefined ? (
        <Meter percent={meterPercent} />
      ) : (
        <span className="h-1" aria-hidden="true" />
      )}
      {note && (
        <span className="truncate font-mono text-xs text-muted-foreground">
          {note}
        </span>
      )}
    </Link>
  )
}

function ServiceProblems({
  id,
  heading,
  services,
}: {
  id: string
  heading: string
  services: ProjectService[]
}) {
  return (
    <section aria-labelledby={id} className={CARD}>
      <div className={CARD_HEAD}>
        <h2 id={id} className="text-sm font-semibold text-destructive">
          {heading}
        </h2>
        {services.length > 3 && (
          <Link
            href="/projects"
            className="py-1 text-sm text-muted-foreground hover:text-foreground"
          >
            {services.length - 3} more in Projects
          </Link>
        )}
      </div>
      <ul className="divide-y divide-border px-4">
        {services.slice(0, 3).map((service) => (
          <li
            key={service.id}
            className="flex items-center justify-between gap-3 py-2.5"
          >
            <span className="min-w-0 text-sm break-words">
              <span className="font-mono font-medium text-foreground">
                {service.name}
              </span>
              {service.targetNodeName && (
                <span className="text-muted-foreground">
                  {" "}
                  on {service.targetNodeName}
                </span>
              )}
              {service.health && isTrouble(service.health.state) && (
                <span className="text-muted-foreground">
                  , {HEALTH_META[service.health.state].label.toLowerCase()}{" "}
                  since {formatDateTime(service.health.at)}
                </span>
              )}
            </span>
            <Link
              href={`/projects/${service.projectId}/services/${service.id}`}
              className="shrink-0 py-1 text-sm font-medium text-foreground underline underline-offset-4"
            >
              Inspect logs
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}

export function DashboardView() {
  const { currentUser, nodes, projects, services } = usePlatformData()
  const isAdmin =
    currentUser.role === USER_ROLE.ADMIN || currentUser.role === USER_ROLE.OWNER
  const { data: auditLogs = [] } = useAuditLogs()
  const { data: backupStatus } = useBackupStatus()
  const backupProblem = hasBackupProblem(backupStatus)

  const [addNodeOpen, setAddNodeOpen] = React.useState(false)
  const [createProjectOpen, setCreateProjectOpen] = React.useState(false)

  const onlineNodes = React.useMemo(
    () => nodes.filter((n) => n.status === NODE_STATUS.ONLINE),
    [nodes]
  )
  const degradedNodes = React.useMemo(
    () => nodes.filter((n) => n.status === NODE_STATUS.DEGRADED),
    [nodes]
  )
  const offlineNodes = React.useMemo(
    () => nodes.filter((n) => n.status === NODE_STATUS.OFFLINE),
    [nodes]
  )
  const runningServices = React.useMemo(
    () =>
      services.filter(
        (s) => s.status === SERVICE_STATUS.RUNNING && !hasFailingContainer(s)
      ),
    [services]
  )
  const unstableServices = React.useMemo(
    () => services.filter(hasFailingContainer),
    [services]
  )
  const failedServices = React.useMemo(
    () => services.filter((s) => s.status === SERVICE_STATUS.FAILED),
    [services]
  )
  const deployingServices = React.useMemo(
    () => services.filter((s) => s.status === SERVICE_STATUS.DEPLOYING),
    [services]
  )

  const certificateProblems = React.useMemo(
    () =>
      services
        .flatMap((service) =>
          (service.domains ?? []).map((domain) => ({
            service,
            domain,
            summary: describeCertificate(domain.certificate),
          }))
        )
        .filter(({ summary }) => ["warning", "error"].includes(summary.tone))
        .sort(
          (a, b) =>
            (a.domain.certificate?.daysLeft ?? 0) -
            (b.domain.certificate?.daysLeft ?? 0)
        ),
    [services]
  )

  const totalCores = nodes.reduce((acc, n) => acc + n.totalCores, 0)
  const totalMemory = sumTotalMemoryGb(nodes)

  // Averages only exist when at least one node reports; otherwise show a dash.
  const hasLoad = onlineNodes.length > 0
  const avgCpu = hasLoad
    ? Math.round(
        onlineNodes.reduce((acc, n) => acc + n.cpuPercent, 0) /
          onlineNodes.length
      )
    : 0
  const avgMem = hasLoad
    ? Math.round(
        onlineNodes.reduce((acc, n) => acc + n.memoryPercent, 0) /
          onlineNodes.length
      )
    : 0

  // Of all disk space together: nodes differ in size, so an average of the percentages would not
  // match the free space next to it.
  const disks = onlineNodes.filter((n) => n.diskPercent > 0)
  const diskTotalGb = disks.reduce((acc, n) => acc + n.diskTotalGb, 0)
  const diskUsedGb = disks.reduce(
    (acc, n) => acc + (n.diskTotalGb * n.diskPercent) / 100,
    0
  )
  const diskPercent =
    diskTotalGb > 0 ? Math.round((diskUsedGb / diskTotalGb) * 100) : undefined

  // Stable fleet order: master always first, the rest alphabetically by
  // name, never by status or load, which change on every poll and would
  // make the list reorder itself under the person's cursor. See
  // lib/adapters.ts#sortNodes; the API layer already returns nodes in this
  // order, this memo just keeps the dashboard's own slice in sync with it.
  const sortedNodes = React.useMemo(() => sortNodes(nodes), [nodes])
  const previewNodes = sortedNodes.slice(0, FLEET_PREVIEW_COUNT)

  // Newest first, with a deterministic tie-breaker
  const recentLogs = React.useMemo(() => {
    return [...auditLogs]
      .sort((a, b) => {
        const diff =
          new Date(b.timestamp).getTime() - new Date(a.timestamp).getTime()
        if (diff !== 0 && !Number.isNaN(diff)) return diff
        return b.id.localeCompare(a.id)
      })
      .slice(0, ACTIVITY_COUNT)
  }, [auditLogs])

  const hasData = nodes.length > 0 || projects.length > 0

  const clusterStatus = React.useMemo(() => {
    if (
      offlineNodes.length > 0 ||
      failedServices.length > 0 ||
      unstableServices.length > 0
    ) {
      const issues: string[] = []
      if (offlineNodes.length > 0) {
        issues.push(`${offlineNodes.length} offline`)
      }
      if (failedServices.length > 0) {
        issues.push(`${failedServices.length} failed`)
      }
      if (unstableServices.length > 0) {
        issues.push(
          `${plural(unstableServices.length, "service")} with failing containers`
        )
      }
      return { label: issues.join(", "), dotClass: "bg-destructive" }
    }
    if (degradedNodes.length > 0) {
      return {
        label: `${plural(degradedNodes.length, "node")} degraded`,
        dotClass: "bg-amber-500",
      }
    }
    if (certificateProblems.length > 0) {
      return {
        label: `${plural(certificateProblems.length, "domain")} with a certificate problem`,
        dotClass: "bg-amber-500",
      }
    }
    if (backupProblem) {
      return { label: "Backups need attention", dotClass: "bg-amber-500" }
    }
    if (deployingServices.length > 0) {
      return {
        label: `Deploying ${plural(deployingServices.length, "service")}`,
        dotClass: "bg-amber-500",
      }
    }
    if (nodes.length > 0 || services.length > 0) {
      return { label: "All systems operational", dotClass: "bg-emerald-500" }
    }
    return { label: "Nothing deployed", dotClass: "bg-muted-foreground" }
  }, [
    nodes.length,
    services.length,
    offlineNodes.length,
    degradedNodes.length,
    failedServices.length,
    unstableServices.length,
    deployingServices.length,
    certificateProblems.length,
    backupProblem,
  ])

  const serviceNote =
    failedServices.length > 0
      ? `${failedServices.length} failed`
      : unstableServices.length > 0
        ? `${unstableServices.length} failing`
        : deployingServices.length > 0
          ? `${deployingServices.length} deploying`
          : plural(projects.length, "project")

  // Something broken comes before something unfinished.
  const hasTrouble =
    failedServices.length > 0 ||
    unstableServices.length > 0 ||
    certificateProblems.length > 0
  const setupCard = isAdmin && (
    <SetupCard
      onAddNode={() => setAddNodeOpen(true)}
      onCreateProject={() => setCreateProjectOpen(true)}
    />
  )

  return (
    <div className="space-y-6 pb-4">
      <header className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
        <div className="min-w-0">
          <h1 className="text-xl leading-7 font-bold text-foreground">
            Cluster
          </h1>
          <p className="mt-2 flex items-center gap-2 text-sm text-muted-foreground">
            <span className={cn("size-2 shrink-0", clusterStatus.dotClass)} />
            <span>{clusterStatus.label}</span>
          </p>
        </div>
        <div className="grid grid-cols-2 gap-2 sm:flex">
          {isAdmin && (
            <Button
              type="button"
              variant="outline"
              onClick={() => setAddNodeOpen(true)}
            >
              <PlusIcon />
              <span>Connect node</span>
            </Button>
          )}
          <Button
            type="button"
            onClick={() => setCreateProjectOpen(true)}
            className="only:col-span-2"
          >
            <PlusIcon />
            <span>Create project</span>
          </Button>
        </div>
      </header>

      {!hasTrouble && setupCard}

      <section
        aria-label="Cluster summary"
        className={cn(CARD, "tk-metrics grid grid-cols-2 lg:grid-cols-5")}
      >
        <Metric
          href="/nodes"
          label="Nodes"
          value={`${onlineNodes.length}`}
          total={`${nodes.length}`}
          note={`${totalCores} vCPU, ${totalMemory} GB RAM`}
        />
        <Metric
          href="/projects"
          label="Services"
          value={`${runningServices.length}`}
          total={`${services.length}`}
          note={serviceNote}
        />
        <Metric
          href="/monitor"
          label="CPU, average"
          value={hasLoad ? `${avgCpu}%` : "-"}
          meterPercent={hasLoad ? avgCpu : undefined}
          note=""
        />
        <Metric
          href="/monitor"
          label="Memory, average"
          value={hasLoad ? `${avgMem}%` : "-"}
          meterPercent={hasLoad ? avgMem : undefined}
          note=""
        />
        <Metric
          href="/nodes"
          label="Disk, total"
          value={diskPercent === undefined ? "-" : `${diskPercent}%`}
          meterPercent={diskPercent}
          note={
            diskPercent === undefined
              ? ""
              : `${Math.round(diskTotalGb - diskUsedGb)} GB free`
          }
          className="col-span-2 lg:col-span-1"
        />
      </section>

      {hasData && <BackupsBar />}

      {!hasData && !isAdmin && (
        <EmptyState
          icon={HardDrivesIcon}
          title="No nodes yet"
          description="Connect a node, then create a project to deploy services onto it."
        />
      )}

      {failedServices.length > 0 && (
        <ServiceProblems
          id="failed-heading"
          heading={`Failed services: ${plural(failedServices.length, "service")} in failed state`}
          services={failedServices}
        />
      )}

      {unstableServices.length > 0 && (
        <ServiceProblems
          id="unstable-heading"
          heading={`${plural(unstableServices.length, "service")} with failing containers`}
          services={unstableServices}
        />
      )}

      {certificateProblems.length > 0 && (
        <section aria-labelledby="certificates-heading" className={CARD}>
          <div className={CARD_HEAD}>
            <h2
              id="certificates-heading"
              className="text-sm font-semibold text-foreground"
            >
              Certificates that need attention
            </h2>
          </div>
          <ul className="divide-y divide-border px-4">
            {certificateProblems.map(({ service, domain, summary }) => (
              <li
                key={`${service.id}-${domain.domain}`}
                className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 py-2.5 text-sm"
              >
                <Link
                  href={`/projects/${service.projectId}/services/${service.id}`}
                  className="min-w-0 font-mono font-medium break-all text-foreground hover:underline"
                >
                  {domain.domain}
                </Link>
                <span className={CERTIFICATE_TONE_CLASS[summary.tone]}>
                  {summary.text}
                </span>
              </li>
            ))}
          </ul>
        </section>
      )}

      {hasTrouble && setupCard}

      {/* The nodes set the height of this row. The activity list fills it and scrolls. */}
      {hasData && (
        <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
          <section
            aria-labelledby="fleet-heading"
            className="flex min-w-0 flex-col gap-3 lg:col-span-8"
          >
            <div className={ROW_HEAD}>
              <h2
                id="fleet-heading"
                className="text-sm font-medium text-foreground"
              >
                Nodes{" "}
                <span className="font-normal text-muted-foreground tabular-nums">
                  {nodes.length}
                </span>
              </h2>
              <div className="flex items-center gap-4 text-sm">
                <Link
                  href="/live"
                  className="py-1 text-muted-foreground hover:text-foreground"
                >
                  Live traffic
                </Link>
                <Link
                  href="/nodes"
                  className="py-1 font-medium text-foreground underline underline-offset-4"
                >
                  All nodes
                </Link>
              </div>
            </div>
            {nodes.length > 0 ? (
              <div
                className={cn(
                  "grid flex-1 gap-6",
                  previewNodes.length > 1 &&
                    "md:grid-cols-2 md:[&>:last-child:nth-child(odd)]:col-span-2"
                )}
              >
                {previewNodes.map((node) => (
                  <NodeCard key={node.id} node={node} />
                ))}
              </div>
            ) : (
              <p
                className={cn(
                  CARD,
                  "flex-1 px-4 py-8 text-sm text-muted-foreground"
                )}
              >
                No nodes connected. Use Connect node to add the first one.
              </p>
            )}
          </section>

          <section
            aria-labelledby="activity-heading"
            className="flex min-w-0 flex-col gap-3 lg:col-span-4"
          >
            <div className={ROW_HEAD}>
              <h2
                id="activity-heading"
                className="text-sm font-medium text-foreground"
              >
                Recent activity
              </h2>
              <Link
                href="/audit-logs"
                className="py-1 text-sm font-medium text-foreground underline underline-offset-4"
              >
                Audit log
              </Link>
            </div>
            <div className="relative flex-1">
              <div
                className={cn(
                  CARD,
                  "max-h-96 overflow-y-auto lg:absolute lg:inset-0 lg:max-h-none"
                )}
              >
                {recentLogs.length > 0 ? (
                  <Timeline className="px-4 pt-4">
                    {recentLogs.map((entry) => (
                      <TimelineItem
                        key={entry.id}
                        dotClass={
                          entry.status === "success"
                            ? "bg-emerald-500"
                            : "bg-destructive"
                        }
                        title={
                          <>
                            {auditActionLabel(entry.action)}
                            {entry.status !== "success" && (
                              <span className="sr-only">, {entry.status}</span>
                            )}
                          </>
                        }
                        time={formatRelativeTime(entry.timestamp)}
                      >
                        {entry.details ||
                          `${entry.actor.name} on ${entry.target}`}
                      </TimelineItem>
                    ))}
                  </Timeline>
                ) : (
                  <p className="px-4 py-8 text-sm text-muted-foreground">
                    No events recorded yet. Deploys, restarts and setting
                    changes appear here.
                  </p>
                )}
              </div>
            </div>
          </section>
        </div>
      )}

      <AddNodeDialog open={addNodeOpen} onOpenChange={setAddNodeOpen} />
      <CreateProjectDialog
        open={createProjectOpen}
        onOpenChange={setCreateProjectOpen}
      />
    </div>
  )
}

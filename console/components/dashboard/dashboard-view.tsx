"use client"

import * as React from "react"
import type { Route } from "next"
import Link from "next/link"
import { Check, Copy, Server } from "lucide-react"

import { BackupsCard } from "@/components/dashboard/backups-card"
import { NodeDrainBadge } from "@/components/nodes/node-drain-badge"
import { NodeIngressBadge } from "@/components/nodes/node-ingress-badge"
import { AddNodeDialog } from "@/components/nodes/add-node-dialog"
import { CreateProjectDialog } from "@/components/projects/create-project-dialog"
import { Button } from "@/components/ui/button"
import { EmptyState } from "@/components/ui/empty-state"
import { usePlatformData } from "@/context/platform-data-context"
import { useAuditLogs } from "@/hooks/use-audit"
import { useBackupStatus } from "@/hooks/use-settings"
import { hasBackupProblem } from "@/lib/backup-status"
import { copyToClipboard } from "@/lib/clipboard"
import {
  formatDateTime,
  formatNodeLocation,
  sortNodes,
  sumTotalMemoryGb,
} from "@/lib/adapters"
import { CERTIFICATE_TONE_CLASS, describeCertificate } from "@/lib/certificate"
import { HEALTH_META, isTrouble } from "@/lib/health-history"
import { hasFailingContainer } from "@/lib/service-status"
import { statusDotClass } from "@/lib/status"
import { cn } from "@/lib/utils"
import {
  NODE_STATUS,
  SERVICE_STATUS,
  type ClusterNode,
  type ProjectService,
} from "@/types/platform"

const FLEET_PREVIEW_COUNT = 6

const CARD = "border border-border bg-card tk-enter"
const CARD_HEAD =
  "flex flex-wrap items-center justify-between gap-x-4 gap-y-2 border-b border-border px-4 py-3"

function loadTone(percent: number): string {
  if (percent > 80) return "text-destructive"
  if (percent > 60) return "text-amber-500"
  return "text-foreground"
}

function barTone(percent: number): string {
  if (percent > 80) return "bg-destructive"
  if (percent > 60) return "bg-amber-500"
  return "bg-muted-foreground"
}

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

function Meter({ percent }: { percent: number }) {
  return (
    <div className="h-1 w-full overflow-hidden bg-border">
      <div
        className={cn("h-full", barTone(percent))}
        style={{ width: `${Math.min(percent, 100)}%` }}
      />
    </div>
  )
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
        "flex min-w-0 flex-col gap-1.5 px-4 py-4 transition-colors outline-none hover:bg-muted focus-visible:bg-muted sm:px-5",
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

function useCopy(text: string) {
  const [copied, setCopied] = React.useState(false)
  const copy = async () => {
    if (await copyToClipboard(text)) {
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    }
  }
  return { copied, copy }
}

function NodeName({ node }: { node: ClusterNode }) {
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-2">
      <span
        className={cn("size-2 shrink-0", statusDotClass(node.status))}
        title={`Node ${node.status}`}
      />
      <Link
        href={`/nodes/${node.id}`}
        className="truncate text-sm font-medium text-foreground hover:underline"
      >
        {node.name}
      </Link>
      <span className="text-xs text-muted-foreground">{node.role}</span>
      <NodeIngressBadge status={node.ingressStatus} />
      <NodeDrainBadge node={node} />
    </div>
  )
}

function CopyIp({ node }: { node: ClusterNode }) {
  const { copied, copy } = useCopy(node.ipAddress)
  return (
    <button
      type="button"
      onClick={() => void copy()}
      className="inline-flex items-center gap-1 py-1 font-mono text-xs text-muted-foreground hover:text-foreground"
      aria-label={
        copied ? "Copied IP address" : `Copy IP address (${node.ipAddress})`
      }
    >
      <span>{node.ipAddress}</span>
      {copied ? (
        <Check className="size-3 text-emerald-500" />
      ) : (
        <Copy className="size-3" />
      )}
    </button>
  )
}

function agentText(node: ClusterNode): string {
  return node.agentConnected
    ? node.agentVersion || "connected"
    : `offline, ${node.lastHeartbeat || "no heartbeat"}`
}

function FleetTiles({ nodes }: { nodes: ClusterNode[] }) {
  return (
    <ul
      className={cn(
        "grid gap-px bg-border",
        nodes.length > 1 && "md:grid-cols-2"
      )}
    >
      {nodes.map((node) => (
        <li key={node.id} className="space-y-3 bg-card p-4">
          <div>
            <NodeName node={node} />
            <p className="mt-0.5 truncate pl-4 text-xs text-muted-foreground">
              {formatNodeLocation(node.location).display}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-x-3 pl-4">
            <CopyIp node={node} />
            <span className="font-mono text-xs text-muted-foreground">
              {agentText(node)}
            </span>
          </div>
          <dl className="space-y-1.5 pl-4">
            {(
              [
                ["CPU", node.cpuPercent],
                ["RAM", node.memoryPercent],
                ["Disk", node.diskPercent],
              ] as const
            ).map(([label, percent]) => (
              <div
                key={label}
                className="grid grid-cols-[2.5rem_1fr_2.5rem] items-center gap-3"
              >
                <dt className="text-xs text-muted-foreground">{label}</dt>
                <dd className="m-0">
                  <Meter percent={percent} />
                </dd>
                <dd
                  className={cn(
                    "m-0 text-right font-mono text-xs tabular-nums",
                    loadTone(percent)
                  )}
                >
                  {percent}%
                </dd>
              </div>
            ))}
          </dl>
          <p className="pl-4 font-mono text-xs text-muted-foreground">
            {plural(node.servicesCount, "service")}
          </p>
        </li>
      ))}
      {nodes.length > 1 && nodes.length % 2 === 1 && (
        <li aria-hidden="true" className="hidden bg-card md:block" />
      )}
    </ul>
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
              Inspect Logs
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}

export function DashboardView() {
  const { nodes, projects, services } = usePlatformData()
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

  // Recent 7 audit events (newest first, deterministic tie-breaker)
  const recentLogs = React.useMemo(() => {
    return [...auditLogs]
      .sort((a, b) => {
        const diff =
          new Date(b.timestamp).getTime() - new Date(a.timestamp).getTime()
        if (diff !== 0 && !Number.isNaN(diff)) return diff
        return b.id.localeCompare(a.id)
      })
      .slice(0, 7)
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
          <Button
            type="button"
            variant="outline"
            onClick={() => setAddNodeOpen(true)}
            className="h-11 gap-1.5 text-sm sm:h-9"
          >
            <span>Connect node</span>
          </Button>
          <Button
            type="button"
            onClick={() => setCreateProjectOpen(true)}
            className="h-11 gap-1.5 text-sm sm:h-9"
          >
            <span>New project</span>
          </Button>
        </div>
      </header>

      <section
        aria-label="Cluster summary"
        className={cn(
          CARD,
          "grid grid-cols-2 divide-x divide-border overflow-hidden *:even:border-r-0 lg:grid-cols-5 lg:*:even:border-r"
        )}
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

      {!hasData && (
        <EmptyState
          icon={Server}
          title="No nodes yet"
          description="Connect a node, then create a project to deploy services onto it."
          actionLabel="Connect node"
          onAction={() => setAddNodeOpen(true)}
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

      {hasData && (
        <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-12">
          <section
            aria-labelledby="fleet-heading"
            className={cn(CARD, "min-w-0 overflow-hidden lg:col-span-8")}
          >
            <div className={CARD_HEAD}>
              <h2
                id="fleet-heading"
                className="text-sm font-semibold text-foreground"
              >
                Nodes{" "}
                <span className="font-mono text-muted-foreground tabular-nums">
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

            {nodes.length > 0 && (
              <p className="border-b border-border px-4 py-2 font-mono text-xs text-muted-foreground">
                {[
                  `${onlineNodes.length} online`,
                  degradedNodes.length > 0 &&
                    `${degradedNodes.length} degraded`,
                  offlineNodes.length > 0 && `${offlineNodes.length} offline`,
                ]
                  .filter(Boolean)
                  .join(", ")}
              </p>
            )}

            {nodes.length > 0 ? (
              <>
                <FleetTiles nodes={previewNodes} />
                {nodes.length > FLEET_PREVIEW_COUNT && (
                  <div className="border-t border-border px-4 py-2.5">
                    <Link
                      href="/nodes"
                      className="text-sm text-muted-foreground hover:text-foreground"
                    >
                      {nodes.length - FLEET_PREVIEW_COUNT} more nodes
                    </Link>
                  </div>
                )}
              </>
            ) : (
              <p className="px-4 py-8 text-sm text-muted-foreground">
                No nodes connected. Use Connect node to add the first one.
              </p>
            )}
          </section>

          <div className="min-w-0 space-y-6 lg:col-span-4">
            <BackupsCard />
            <section aria-labelledby="activity-heading" className={CARD}>
              <div className={CARD_HEAD}>
                <h2
                  id="activity-heading"
                  className="text-sm font-semibold text-foreground"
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

              {recentLogs.length > 0 ? (
                <ol className="px-4 py-3">
                  {recentLogs.map((entry, index) => {
                    const isLast = index === recentLogs.length - 1
                    return (
                      <li
                        key={entry.id}
                        className="grid grid-cols-[14px_1fr] gap-3"
                      >
                        <div className="flex flex-col items-center">
                          <span
                            className={cn(
                              "mt-1.5 size-1.5 shrink-0",
                              entry.status === "success"
                                ? "bg-emerald-500"
                                : "bg-destructive"
                            )}
                            title={entry.status}
                          />
                          {!isLast && (
                            <span className="mt-1 w-px flex-1 bg-border" />
                          )}
                        </div>
                        <div
                          className={cn("min-w-0", isLast ? "pb-1" : "pb-4")}
                        >
                          <div className="flex items-center justify-between gap-2">
                            <span className="truncate font-mono text-xs font-medium text-foreground">
                              {entry.action}
                            </span>
                            <span className="shrink-0 font-mono text-xs text-muted-foreground">
                              {formatRelativeTime(entry.timestamp)}
                            </span>
                          </div>
                          <p className="mt-0.5 truncate text-xs text-muted-foreground">
                            {entry.details ||
                              `${entry.actor.name} on ${entry.target}`}
                          </p>
                        </div>
                      </li>
                    )
                  })}
                </ol>
              ) : (
                <p className="px-4 py-8 text-sm text-muted-foreground">
                  No events recorded yet. Deploys, restarts and setting changes
                  appear here.
                </p>
              )}
            </section>
          </div>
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

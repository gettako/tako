"use client"

import * as React from "react"
import {
  ArrowSquareOutIcon,
  CheckIcon,
  CopyIcon,
  WarningIcon,
} from "@phosphor-icons/react"

import { DeployKey } from "@/components/services/deploy-key"
import { isSshRepository } from "@/lib/git"
import { Button } from "@/components/ui/button"
import { Meter } from "@/components/nodes/node-load"
import { ComposeVolumes } from "@/components/services/compose-volumes"
import { ServiceImageCheck } from "@/components/services/service-image-check"
import { ServiceHealthHistory } from "@/components/services/service-health-history"
import { ServiceMetricsChart } from "@/components/services/service-metrics-chart"
import { CertificateStatus } from "@/components/services/certificate-status"
import { lastExitLabel, resolveDomainContainer } from "@/lib/container"
import {
  domainEntryPoint,
  domainInternalPath,
  domainUrl,
  normalizePath,
} from "@/lib/domain"
import {
  ClusterNode,
  Project,
  ProjectService,
  SERVICE_STATUS,
} from "@/types/platform"
import { copyToClipboard } from "@/lib/clipboard"
import {
  formatRelativeTime,
  formatCommitHash,
  formatHostExposureLabel,
} from "@/lib/adapters"
import { useServiceMetrics } from "@/hooks/use-services"
import { cn } from "@/lib/utils"
import { domainsNotRouted } from "@/lib/ingress"
import { getDeploymentStatusMeta } from "@/lib/status"
import { NODE_STATUS, SERVICE_TYPE } from "@/types/platform"

interface ServiceOverviewTabProps {
  service: ProjectService
  project?: Project
  targetNode?: ClusterNode
  onNavigateTab: (
    tab:
      | "overview"
      | "deployments"
      | "terminal"
      | "logs"
      | "config"
      | "settings"
  ) => void
}

export function ServiceOverviewTab({
  service,
  targetNode,
  onNavigateTab,
}: ServiceOverviewTabProps) {
  const [copiedDomain, setCopiedDomain] = React.useState<string | null>(null)
  const connections = [
    {
      from: "Other services on this node",
      address: service.internalConnectionString,
    },
    {
      from: service.publishToHost ? "Any network" : "The node itself",
      address: service.connectionString,
    },
  ].filter((connection) => connection.address)

  const handleCopy = async (text: string, id: string) => {
    if (await copyToClipboard(text)) {
      setCopiedDomain(id)
      setTimeout(() => setCopiedDomain(null), 2000)
    }
  }

  const domains = service.domains ?? []

  const { data: metricsHistory } = useServiceMetrics(service.id)
  const latestSample = React.useMemo(() => {
    if (!Array.isArray(metricsHistory) || metricsHistory.length === 0) {
      return null
    }
    return metricsHistory[metricsHistory.length - 1]
  }, [metricsHistory])

  const specs = service.resourceSpecs

  const effectiveCpuPercent =
    service.metrics.cpuPercent > 0
      ? service.metrics.cpuPercent
      : latestSample
        ? Math.round(latestSample.cpu * 10) / 10
        : 0
  const effectiveMemoryMb =
    service.metrics.memoryMb > 0
      ? service.metrics.memoryMb
      : latestSample
        ? Math.round(latestSample.memory)
        : 0
  // Usage is the sum over all containers, so the limit is too. A Compose stack has its limits in
  // the compose file: Docker reports the memory limit, and nothing reports the CPU limit.
  const isExternal = service.type === SERVICE_TYPE.EXTERNAL
  const isCompose = service.type === SERVICE_TYPE.COMPOSE
  const nodeMemoryMb = (targetNode?.totalMemoryGb ?? 0) * 1024
  const enforcedMemoryMb = service.metrics.memoryLimitMb
  const effectiveCpuLimit = isCompose ? 0 : specs.cpuLimit * specs.replicas
  // Without a limit Docker reports the memory of the node, which is rounded here.
  const effectiveMemoryLimitMb = !isCompose
    ? (specs.memoryLimitMb || 0) * specs.replicas
    : enforcedMemoryMb < nodeMemoryMb * 0.99
      ? enforcedMemoryMb
      : 0
  const cpuNote =
    effectiveCpuLimit > 0
      ? `limit ${effectiveCpuLimit} vCPU${specs.cpuReservation ? `, reserved ${specs.cpuReservation}` : ""}`
      : isCompose
        ? "limit set in the compose file, if any"
        : `no limit${targetNode?.totalCores ? `, node has ${targetNode.totalCores} vCPU` : ""}`

  const memoryCapacityMb = effectiveMemoryLimitMb || nodeMemoryMb
  const memoryPercent =
    memoryCapacityMb > 0
      ? Math.min(100, Math.round((effectiveMemoryMb / memoryCapacityMb) * 100))
      : (latestSample?.memoryPercent ?? 0)
  const memoryNote =
    effectiveMemoryLimitMb > 0
      ? `${memoryPercent}% of ${effectiveMemoryLimitMb} MB`
      : isCompose && (!enforcedMemoryMb || !nodeMemoryMb)
        ? "limit set in the compose file, if any"
        : `no limit${nodeMemoryMb ? `, node has ${targetNode?.totalMemoryGb} GB` : ""}`

  const deployment = service.lastDeployment
  const deploymentMeta = getDeploymentStatusMeta(deployment.status)

  const cardHead =
    "flex flex-wrap items-center justify-between gap-x-4 gap-y-1 border-b border-border px-4 py-3"
  const cardTitle = "text-sm font-medium text-foreground"
  const cardLink =
    "py-1 text-sm font-medium text-foreground underline underline-offset-4"

  return (
    <div className="space-y-6">
      {service.status === SERVICE_STATUS.NOT_DEPLOYED &&
        isSshRepository(service.gitRepo) && (
          <section
            aria-label="Deploy Key"
            className="tk-enter border border-border bg-card px-4 py-3"
          >
            <DeployKey serviceId={service.id} />
          </section>
        )}
      {(service.databaseType || service.connectionString) && (
        <section
          aria-labelledby="db-heading"
          className="tk-enter border border-border bg-card"
        >
          <div className={cardHead}>
            <h2 id="db-heading" className={cardTitle}>
              Database Connection
              {service.databaseType && (
                <span className="font-normal text-muted-foreground">
                  {" "}
                  {service.databaseType}
                  {service.databaseVersion ? ` ${service.databaseVersion}` : ""}
                </span>
              )}
            </h2>
            <span
              className={cn(
                "inline-flex items-center gap-1.5 text-xs",
                service.publishToHost
                  ? "text-amber-500"
                  : "text-muted-foreground"
              )}
            >
              <span>{formatHostExposureLabel(service.publishToHost)}</span>
            </span>
          </div>

          {connections.length > 0 && (
            <dl className="space-y-3 px-4 py-3 text-xs">
              {connections.map(({ from, address }) => (
                <div key={from} className="gap-4 sm:flex">
                  <dt className="shrink-0 text-muted-foreground sm:w-44">
                    {from}
                  </dt>
                  <dd className="font-mono break-all text-foreground">
                    {address}
                  </dd>
                </div>
              ))}
            </dl>
          )}
        </section>
      )}

      {!isExternal && (
        <section
          aria-label="Resource usage"
          className="tk-metrics tk-enter grid grid-cols-2 border border-border bg-card lg:grid-cols-4"
        >
          <div className="flex flex-col gap-1.5 px-4 py-4 sm:px-5">
            <span className="text-xs text-muted-foreground">
              CPU Allocation
            </span>
            <span className="font-heading text-2xl font-medium text-foreground tabular-nums">
              {effectiveCpuPercent}%
            </span>
            <Meter percent={effectiveCpuPercent} />
            <span className="font-mono text-xs text-muted-foreground">
              {cpuNote}
            </span>
          </div>

          <div className="flex flex-col gap-1.5 px-4 py-4 sm:px-5">
            <span className="text-xs text-muted-foreground">Memory Usage</span>
            <span className="font-heading text-2xl font-medium text-foreground tabular-nums">
              {effectiveMemoryMb}
              <span className="text-base text-muted-foreground"> MB</span>
            </span>
            <Meter percent={memoryPercent} />
            <span className="font-mono text-xs text-muted-foreground">
              {memoryNote}
            </span>
          </div>

          <div className="flex flex-col gap-1.5 border-t border-border px-4 py-4 sm:px-5 lg:border-t-0">
            <span className="text-xs text-muted-foreground">Network In</span>
            <span className="font-heading text-2xl font-medium text-foreground tabular-nums">
              {service.metrics.networkRxMb}
              <span className="text-base text-muted-foreground"> MB/s</span>
            </span>
            <span className="font-mono text-xs text-muted-foreground">
              RX Rate
            </span>
          </div>

          <div className="flex flex-col gap-1.5 border-t border-border px-4 py-4 sm:px-5 lg:border-t-0">
            <span className="text-xs text-muted-foreground">Network Out</span>
            <span className="font-heading text-2xl font-medium text-foreground tabular-nums">
              {service.metrics.networkTxMb}
              <span className="text-base text-muted-foreground"> MB/s</span>
            </span>
            <span className="font-mono text-xs text-muted-foreground">
              TX Rate
            </span>
          </div>
        </section>
      )}

      {service.oomKills ? (
        <p className="flex items-start gap-2 text-sm text-destructive">
          <WarningIcon className="mt-0.5 size-4 shrink-0" />
          <span>
            Killed {service.oomKills}× for exceeding its memory limit in the
            last 24 hours, last {formatRelativeTime(service.lastOomAt)}. Raise
            the limit in Settings or find the leak.
          </span>
        </p>
      ) : null}

      <ServiceHealthHistory serviceId={service.id} />

      {service.containerRuntime?.length ? (
        <section
          aria-labelledby="containers-heading"
          className="tk-enter min-w-0 overflow-x-auto border border-border bg-card"
        >
          <div className={cardHead}>
            <h2 id="containers-heading" className={cardTitle}>
              Containers
            </h2>
          </div>
          <table className="w-full text-left text-xs">
            <thead className="text-muted-foreground">
              <tr className="border-b border-border">
                <th className="px-4 py-2 font-normal">Name</th>
                <th className="px-4 py-2 font-normal">Restarts</th>
                <th className="hidden px-4 py-2 font-normal sm:table-cell">
                  Last Exit
                </th>
                <th className="px-4 py-2 font-normal">Started</th>
                <th className="hidden px-4 py-2 font-normal sm:table-cell">
                  Exited
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {service.containerRuntime.map((c) => (
                <tr key={c.name}>
                  <td className="px-4 py-2 font-mono break-all text-foreground">
                    {c.name}
                  </td>
                  <td
                    className={cn(
                      "px-4 py-2 tabular-nums",
                      c.restartCount > 0
                        ? "text-amber-500"
                        : "text-muted-foreground"
                    )}
                  >
                    {c.restartCount}
                  </td>
                  <td
                    className={cn(
                      "hidden px-4 py-2 sm:table-cell",
                      c.oomKilled ? "text-destructive" : "text-muted-foreground"
                    )}
                  >
                    {lastExitLabel(c)}
                  </td>
                  <td className="px-4 py-2 text-muted-foreground">
                    {formatRelativeTime(c.startedAt)}
                  </td>
                  <td className="hidden px-4 py-2 text-muted-foreground sm:table-cell">
                    {c.finishedAt ? formatRelativeTime(c.finishedAt) : "—"}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      ) : null}

      {isCompose && <ComposeVolumes serviceId={service.id} />}

      {!isExternal && (
        <ServiceMetricsChart
          serviceId={service.id}
          memoryLimitMb={effectiveMemoryLimitMb}
        />
      )}

      <div
        className={cn(
          "grid grid-cols-1 items-start gap-6",
          !isExternal && "lg:grid-cols-2"
        )}
      >
        <section
          aria-labelledby="endpoints-heading"
          className="tk-enter min-w-0 border border-border bg-card"
        >
          <div className={cardHead}>
            <h2 id="endpoints-heading" className={cardTitle}>
              Domains
            </h2>
            <button
              type="button"
              onClick={() => onNavigateTab("settings")}
              className={cardLink}
            >
              Configure in Settings
            </button>
          </div>

          {domains.length > 0 ? (
            <ul className="divide-y divide-border px-4">
              {domains.map((dom) => {
                const secure = dom.https ?? true
                const path = normalizePath(dom.path)
                const internalPath = domainInternalPath(dom)
                const entryPoint = domainEntryPoint(dom)
                const targetContainer = resolveDomainContainer(service, dom)
                const url = domainUrl(dom)
                const notRouted = domainsNotRouted(targetNode)

                return (
                  <li
                    key={dom.id}
                    className="flex items-start justify-between gap-3 py-3"
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
                        <span className="font-mono text-sm font-medium break-all text-foreground">
                          {url}
                        </span>
                        {dom.isPrimary && (
                          <span className="text-xs text-muted-foreground">
                            Primary
                          </span>
                        )}
                        <span
                          className={cn(
                            "inline-flex items-center gap-1 text-xs",
                            notRouted || !secure
                              ? "text-amber-500"
                              : "text-muted-foreground"
                          )}
                        >
                          {notRouted ? "Not routed" : secure ? "HTTPS" : "HTTP"}
                        </span>
                      </div>
                      <p className="mt-1 font-mono text-xs text-muted-foreground">
                        {path} to {internalPath}, {entryPoint},{" "}
                        {isExternal
                          ? service.upstream
                          : `container ${targetContainer?.name ?? "unset"}, port ${dom.targetPort}/${dom.targetProtocol ?? "tcp"}`}
                      </p>
                      {secure && !notRouted && (
                        <CertificateStatus
                          serviceId={service.id}
                          domain={dom.domain}
                          nodeName={targetNode?.name ?? "the node"}
                          certificate={dom.certificate}
                        />
                      )}
                    </div>

                    <div className="flex shrink-0 items-center">
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        onClick={() => handleCopy(url, dom.id)}
                        title={
                          copiedDomain === dom.id
                            ? "Copied Full URL"
                            : "Copy Full URL"
                        }
                        aria-label={
                          copiedDomain === dom.id
                            ? "Copied Full URL"
                            : "Copy Full URL"
                        }
                      >
                        {copiedDomain === dom.id ? (
                          <CheckIcon className="text-emerald-500" />
                        ) : (
                          <CopyIcon className="text-muted-foreground" />
                        )}
                      </Button>
                      {!notRouted && (
                        <a
                          href={url}
                          target="_blank"
                          rel="noopener noreferrer"
                          className="inline-flex size-8 items-center justify-center text-muted-foreground hover:bg-muted hover:text-foreground"
                          title="Open Endpoint in New Tab"
                          aria-label="Open Endpoint in New Tab"
                        >
                          <ArrowSquareOutIcon className="size-3.5" />
                        </a>
                      )}
                    </div>
                  </li>
                )
              })}
            </ul>
          ) : (
            <p className="px-4 py-6 text-sm text-muted-foreground">
              No domains attached. Add one in Settings to route traffic here.
            </p>
          )}

          {service.portMappings.length > 0 && (
            <div className="border-t border-border">
              <h3 className="px-4 pt-3 text-sm font-semibold text-foreground">
                Container Port Mappings
              </h3>
              <ul className="mt-1 divide-y divide-border px-4 font-mono text-xs">
                {service.portMappings.map((pm, idx) => (
                  <li
                    key={idx}
                    className="flex items-center justify-between py-2 text-foreground"
                  >
                    <span className="tabular-nums">
                      {pm.host} to {pm.container}
                    </span>
                    <span className="tk-label text-muted-foreground">
                      {pm.protocol}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </section>

        {!isExternal && (
          <section
            aria-labelledby="deployment-heading"
            className="tk-enter min-w-0 border border-border bg-card"
          >
            <div className={cardHead}>
              <h2 id="deployment-heading" className={cardTitle}>
                Current Active Deployment
              </h2>
              <button
                type="button"
                onClick={() => onNavigateTab("deployments")}
                className={cardLink}
              >
                View Pipeline &amp; Logs
              </button>
            </div>

            <div className="space-y-2 px-4 py-3">
              <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
                <div className="flex items-center gap-2">
                  <span
                    className="font-mono text-sm font-medium text-foreground"
                    title={deployment.commitHash}
                  >
                    commit {formatCommitHash(deployment.commitHash)}
                  </span>
                  <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground">
                    <span className={cn("size-2", deploymentMeta.dotClass)} />
                    {deploymentMeta.label}
                  </span>
                </div>
                <span className="font-mono text-xs text-muted-foreground">
                  {deployment.startedAt}
                </span>
              </div>
              <p className="font-mono text-xs text-foreground">
                {deployment.message}
              </p>
              <p className="font-mono text-xs text-muted-foreground">
                Trigger: {deployment.triggerBy}, build duration:{" "}
                {deployment.duration}
              </p>
            </div>

            <dl className="tk-metrics grid grid-cols-2 border-t border-border text-xs">
              {service.type === SERVICE_TYPE.IMAGE ? (
                <ServiceImageCheck service={service} />
              ) : (
                <div
                  className={cn(
                    "px-4 py-3",
                    !service.restartPolicy && "col-span-2"
                  )}
                >
                  <dt className="text-muted-foreground">Git Repository</dt>
                  <dd
                    className="mt-1 truncate font-mono font-medium text-foreground"
                    title={service.gitRepo || undefined}
                  >
                    {service.gitRepo || "—"}
                  </dd>
                  {service.gitBranch && (
                    <dd className="mt-0.5 truncate font-mono text-muted-foreground">
                      branch {service.gitBranch}
                      {service.triggerType === "none" && ", auto-deploy off"}
                    </dd>
                  )}
                </div>
              )}
              {service.restartPolicy && (
                <div className="px-4 py-3">
                  <dt className="text-muted-foreground">Restart Policy</dt>
                  <dd className="mt-1 font-mono font-medium text-foreground">
                    {service.restartPolicy}
                  </dd>
                </div>
              )}
            </dl>
          </section>
        )}
      </div>

      {!isExternal && (
        <section
          aria-labelledby="activity-heading"
          className="tk-enter border border-border bg-card"
        >
          <div className={cardHead}>
            <h2 id="activity-heading" className={cardTitle}>
              Recent Container Activity &amp; Lifecycle
            </h2>
          </div>

          <ul className="divide-y divide-border px-4 font-mono text-xs">
            <li className="flex items-center justify-between gap-3 py-2.5">
              <span className="flex min-w-0 items-center gap-2.5">
                <span
                  className={cn(
                    "size-2 shrink-0",
                    targetNode?.status === NODE_STATUS.OFFLINE
                      ? "bg-destructive"
                      : targetNode?.status === NODE_STATUS.DEGRADED
                        ? "bg-amber-500"
                        : "bg-muted-foreground"
                  )}
                />
                <span className="font-medium text-foreground">
                  Agent Heartbeat
                </span>
                <span className="truncate text-muted-foreground">
                  last from {targetNode?.name ?? "unknown node"}
                </span>
              </span>
              <span className="shrink-0 text-muted-foreground">
                {targetNode?.lastHeartbeat || "unknown"}
              </span>
            </li>

            <li className="flex items-center justify-between gap-3 py-2.5">
              <span className="flex min-w-0 items-center gap-2.5">
                <span
                  className={cn("size-2 shrink-0", deploymentMeta.dotClass)}
                />
                <span className="font-medium text-foreground">
                  Deployment {deploymentMeta.label}
                </span>
                <span
                  className="truncate text-muted-foreground"
                  title={deployment.commitHash}
                >
                  commit {formatCommitHash(deployment.commitHash)}
                </span>
              </span>
              <span className="shrink-0 text-muted-foreground">
                {deployment.startedAt}
              </span>
            </li>

            <li className="flex items-center justify-between gap-3 py-2.5">
              <span className="flex min-w-0 items-center gap-2.5">
                <span className="size-2 shrink-0 bg-muted-foreground" />
                <span className="font-medium text-foreground">
                  Container Configuration
                </span>
                <span className="truncate text-muted-foreground">
                  {service.envVars.length} environment variables loaded
                </span>
              </span>
            </li>
          </ul>
        </section>
      )}
    </div>
  )
}

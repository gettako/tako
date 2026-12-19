"use client"

import * as React from "react"
import {
  Check,
  Copy,
  AlertTriangle,
  ExternalLink,
  Eye,
  EyeOff,
  Loader2,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { ServiceMetricsChart } from "@/components/services/service-metrics-chart"
import { resolveDomainContainer } from "@/lib/container"
import {
  domainEntryPoint,
  domainInternalPath,
  domainUrl,
  normalizePath,
} from "@/lib/domain"
import { ClusterNode, Project, ProjectService } from "@/types/platform"
import { copyToClipboard } from "@/lib/clipboard"
import {
  formatRelativeTime,
  formatCommitHash,
  formatHostExposureLabel,
  isMaskedConnectionString,
} from "@/lib/adapters"
import { useServiceMetrics } from "@/hooks/use-services"
import { getService } from "@/services/services.service"
import { cn } from "@/lib/utils"
import { domainsNotRouted } from "@/lib/ingress"
import { getDeploymentStatusMeta } from "@/lib/status"
import { NODE_STATUS } from "@/types/platform"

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
  const [revealedConnectionString, setRevealedConnectionString] =
    React.useState<string | null>(null)
  const [isRevealingSecret, setIsRevealingSecret] = React.useState(false)
  const [revealError, setRevealError] = React.useState<string | null>(null)

  const displayedConnectionString =
    revealedConnectionString ?? service.connectionString ?? ""
  const isConnectionMasked = isMaskedConnectionString(displayedConnectionString)

  const handleRevealConnectionString = async () => {
    if (revealedConnectionString) {
      setRevealedConnectionString(null)
      return
    }
    if (isRevealingSecret) return
    setIsRevealingSecret(true)
    setRevealError(null)
    try {
      const detail = await getService(service.id)
      if (detail.connectionString) {
        setRevealedConnectionString(detail.connectionString)
        if (isMaskedConnectionString(detail.connectionString)) {
          setRevealError(
            "Admin permission is required to view unmasked database credentials."
          )
        }
      }
    } catch (err) {
      setRevealError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to fetch service connection details."
      )
    } finally {
      setIsRevealingSecret(false)
    }
  }

  const handleCopy = async (text: string, id: string) => {
    if (await copyToClipboard(text)) {
      setCopiedDomain(id)
      setTimeout(() => setCopiedDomain(null), 2000)
    }
  }

  const domains = service.domains ?? []

  const { data: metricsHistory } = useServiceMetrics(service.id, "1h")
  const latestSample = React.useMemo(() => {
    if (!Array.isArray(metricsHistory) || metricsHistory.length === 0) {
      return null
    }
    return metricsHistory[metricsHistory.length - 1]
  }, [metricsHistory])

  // Reservations and CPU limit are only shown when the server reported them.
  const reportedSpecs = service.resourceSpecs
  const specs = reportedSpecs || {
    cpuReservation: 0,
    cpuLimit: 0,
    memoryReservationMb: 0,
    memoryLimitMb: service.metrics.memoryLimitMb || 0,
    replicas: 1,
  }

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
  const effectiveMemoryLimitMb = specs.memoryLimitMb || 0

  const memoryPercent =
    effectiveMemoryLimitMb > 0
      ? Math.min(
          100,
          Math.round((effectiveMemoryMb / effectiveMemoryLimitMb) * 100)
        )
      : (latestSample?.memoryPercent ?? 0)

  const deployment = service.lastDeployment
  const deploymentMeta = getDeploymentStatusMeta(deployment.status)

  const cardHead =
    "flex flex-wrap items-center justify-between gap-x-4 gap-y-1 border-b border-border px-4 py-3"
  const cardTitle = "text-sm font-medium text-foreground"
  const cardLink =
    "py-1 text-sm font-medium text-foreground underline underline-offset-4"

  return (
    <div className="space-y-6">
      {(service.databaseType || service.connectionString) && (
        <section
          aria-labelledby="db-heading"
          className="rounded-md border border-border bg-card"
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

          {displayedConnectionString && (
            <div className="flex flex-wrap items-center justify-between gap-2 px-4 py-3 font-mono text-xs">
              <code className="break-all text-foreground">
                {displayedConnectionString}
              </code>
              <div className="flex shrink-0 items-center gap-1.5">
                <Button
                  type="button"
                  variant="outline"
                  size="xs"
                  disabled={isRevealingSecret}
                  onClick={() => void handleRevealConnectionString()}
                  className="h-8 gap-1 text-xs"
                >
                  {isRevealingSecret ? (
                    <Loader2 className="size-3 animate-spin" />
                  ) : revealedConnectionString && !isConnectionMasked ? (
                    <EyeOff className="size-3" />
                  ) : (
                    <Eye className="size-3" />
                  )}
                  <span>
                    {revealedConnectionString && !isConnectionMasked
                      ? "Hide"
                      : "Reveal"}
                  </span>
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  size="xs"
                  onClick={() =>
                    void handleCopy(displayedConnectionString, "conn-string")
                  }
                  className="h-8 gap-1 text-xs"
                >
                  {copiedDomain === "conn-string" ? (
                    <Check className="size-3 text-emerald-500" />
                  ) : (
                    <Copy className="size-3" />
                  )}
                  <span>
                    {copiedDomain === "conn-string" ? "Copied" : "Copy"}
                  </span>
                </Button>
              </div>
            </div>
          )}

          {revealError && (
            <p className="border-t border-border px-4 py-2.5 text-xs text-amber-500">
              {revealError}
            </p>
          )}
        </section>
      )}

      <section
        aria-label="Resource usage"
        className="grid grid-cols-2 divide-x divide-border overflow-hidden rounded-md border border-border bg-card lg:grid-cols-4"
      >
        <div className="flex flex-col gap-1.5 px-4 py-4 sm:px-5">
          <span className="text-xs text-muted-foreground">CPU Allocation</span>
          <span className="font-mono text-2xl font-medium text-foreground tabular-nums">
            {effectiveCpuPercent}%
          </span>
          <div className="h-1 w-full overflow-hidden rounded-full bg-border">
            <div
              className={cn(
                "h-full rounded-full",
                effectiveCpuPercent > 80
                  ? "bg-destructive"
                  : "bg-muted-foreground"
              )}
              style={{ width: `${Math.min(100, effectiveCpuPercent)}%` }}
            />
          </div>
          <span className="font-mono text-xs text-muted-foreground">
            {reportedSpecs &&
              `limit ${specs.cpuLimit} vCPU${specs.cpuReservation ? `, reserved ${specs.cpuReservation}` : ""}`}
          </span>
        </div>

        <div className="flex flex-col gap-1.5 px-4 py-4 sm:px-5">
          <span className="text-xs text-muted-foreground">Memory Usage</span>
          <span className="font-mono text-2xl font-medium text-foreground tabular-nums">
            {effectiveMemoryMb}
            <span className="text-base text-muted-foreground"> MB</span>
          </span>
          <div className="h-1 w-full overflow-hidden rounded-full bg-border">
            <div
              className={cn(
                "h-full rounded-full",
                memoryPercent > 85 ? "bg-destructive" : "bg-muted-foreground"
              )}
              style={{ width: `${memoryPercent}%` }}
            />
          </div>
          <span className="font-mono text-xs text-muted-foreground">
            {effectiveMemoryLimitMb > 0 &&
              `${memoryPercent}% of ${effectiveMemoryLimitMb} MB`}
          </span>
        </div>

        <div className="flex flex-col gap-1.5 border-t border-border px-4 py-4 sm:px-5 lg:border-t-0">
          <span className="text-xs text-muted-foreground">Network Ingress</span>
          <span className="font-mono text-2xl font-medium text-foreground tabular-nums">
            {service.metrics.networkRxMb}
            <span className="text-base text-muted-foreground"> MB</span>
          </span>
          <span className="font-mono text-xs text-muted-foreground">
            cumulative RX
          </span>
        </div>

        <div className="flex flex-col gap-1.5 border-t border-border px-4 py-4 sm:px-5 lg:border-t-0">
          <span className="text-xs text-muted-foreground">Network Egress</span>
          <span className="font-mono text-2xl font-medium text-foreground tabular-nums">
            {service.metrics.networkTxMb}
            <span className="text-base text-muted-foreground"> MB</span>
          </span>
          <span className="font-mono text-xs text-muted-foreground">
            cumulative TX
          </span>
        </div>
      </section>

      {service.oomKills ? (
        <p className="flex items-start gap-2 text-sm text-destructive">
          <AlertTriangle className="mt-0.5 size-4 shrink-0" />
          <span>
            Killed {service.oomKills}× for exceeding its memory limit in the
            last 24 hours, last {formatRelativeTime(service.lastOomAt)}. Raise
            the limit in Settings or find the leak.
          </span>
        </p>
      ) : null}

      <ServiceMetricsChart
        serviceId={service.id}
        serviceSlug={service.slug}
        cpuLimit={specs.cpuLimit}
        memoryLimitMb={specs.memoryLimitMb}
      />

      <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-2">
        <section
          aria-labelledby="endpoints-heading"
          className="min-w-0 rounded-md border border-border bg-card"
        >
          <div className={cardHead}>
            <h2 id="endpoints-heading" className={cardTitle}>
              Routing &amp; Ingress Endpoints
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
                        {path} to {internalPath}, {entryPoint}, container{" "}
                        {targetContainer?.name ?? "unset"}, port{" "}
                        {dom.targetPort}/{dom.targetProtocol ?? "tcp"}
                      </p>
                    </div>

                    <div className="flex shrink-0 items-center">
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        onClick={() => handleCopy(url, dom.id)}
                        title={
                          copiedDomain === dom.id
                            ? "Copied full URL"
                            : "Copy full URL"
                        }
                        aria-label={
                          copiedDomain === dom.id
                            ? "Copied full URL"
                            : "Copy full URL"
                        }
                      >
                        {copiedDomain === dom.id ? (
                          <Check className="size-3.5 text-emerald-500" />
                        ) : (
                          <Copy className="size-3.5 text-muted-foreground" />
                        )}
                      </Button>
                      {!notRouted && (
                        <a
                          href={url}
                          target="_blank"
                          rel="noopener noreferrer"
                          className="inline-flex size-8 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground"
                          title="Open endpoint in new tab"
                          aria-label="Open endpoint in new tab"
                        >
                          <ExternalLink className="size-3.5" />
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
              <h3 className="px-4 pt-3 text-sm font-medium text-foreground">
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
                    <span className="text-muted-foreground uppercase">
                      {pm.protocol}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </section>

        <section
          aria-labelledby="deployment-heading"
          className="min-w-0 rounded-md border border-border bg-card"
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
                  <span
                    className={cn(
                      "size-2 rounded-full",
                      deploymentMeta.dotClass
                    )}
                  />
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

          <dl className="grid grid-cols-2 divide-x divide-border border-t border-border text-xs">
            <div className="px-4 py-3">
              <dt className="text-muted-foreground">Git Repository</dt>
              <dd className="mt-1 truncate font-mono font-medium text-foreground">
                {service.gitBranch}
              </dd>
            </div>
            <div className="px-4 py-3">
              <dt className="text-muted-foreground">Restart Policy</dt>
              <dd className="mt-1 font-mono font-medium text-foreground">
                {service.restartPolicy}
              </dd>
            </div>
          </dl>
        </section>
      </div>

      <section
        aria-labelledby="activity-heading"
        className="rounded-md border border-border bg-card"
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
                  "size-2 shrink-0 rounded-full",
                  targetNode?.status === NODE_STATUS.OFFLINE
                    ? "bg-destructive"
                    : targetNode?.status === NODE_STATUS.DEGRADED
                      ? "bg-amber-500"
                      : "bg-muted-foreground"
                )}
              />
              <span className="font-medium text-foreground">
                gRPC Heartbeat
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
                className={cn(
                  "size-2 shrink-0 rounded-full",
                  deploymentMeta.dotClass
                )}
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
              <span className="size-2 shrink-0 rounded-full bg-muted-foreground" />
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
    </div>
  )
}

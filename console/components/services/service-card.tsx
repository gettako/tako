"use client"

import * as React from "react"
import Link from "next/link"
import {
  ArrowRightIcon,
  CircleNotchIcon,
  GitCommitIcon,
  HardDrivesIcon,
  PushPinIcon,
  RocketLaunchIcon,
  TrashIcon,
} from "@phosphor-icons/react"

import { ActionsMenu } from "@/components/ui/actions-menu"
import { ServiceIcon } from "@/components/ui/service-icon"
import { Button, buttonVariants } from "@/components/ui/button"
import { serviceStatusReason } from "@/lib/service-status"
import { usePlatformData } from "@/context/platform-data-context"
import {
  SERVICE_STATUS,
  SERVICE_TYPE,
  SERVICE_TYPE_LABELS,
  type ProjectService,
} from "@/types/platform"
import { activeStatusDotClass, statusDotClass } from "@/lib/status"
import { formatCommitHash, formatRelativeTime } from "@/lib/adapters"
import { failureMessage } from "@/lib/failure"
import { formatPortMappingDisplay } from "@/lib/ports"
import { cn } from "@/lib/utils"

interface ServiceCardProps {
  service: ProjectService
  onDelete?: (id: string) => void
}

export function ServiceCard({ service, onDelete }: ServiceCardProps) {
  const { triggerDeploy, activeDeployingId, nodes } = usePlatformData()
  const statusReason = serviceStatusReason(service, nodes)
  const isExternal = service.type === SERVICE_TYPE.EXTERNAL
  const isDeploying =
    activeDeployingId === service.id ||
    service.status === SERVICE_STATUS.DEPLOYING
  const isRunning = service.status === SERVICE_STATUS.RUNNING

  const [deployError, setDeployError] = React.useState("")
  const handleDeploy = async (e: React.MouseEvent) => {
    e.stopPropagation()
    setDeployError("")
    try {
      await triggerDeploy(service.id)
    } catch (err) {
      setDeployError(failureMessage(`deploy ${service.name}`, err))
    }
  }

  const primaryPort = service.portMappings[0]
  const extraPortsCount =
    service.portMappings.length > 1 ? service.portMappings.length - 1 : 0
  const allPortsTooltip = service.portMappings
    .map((p) => formatPortMappingDisplay(p))
    .join(", ")

  return (
    <div className="group tk-enter relative flex flex-col justify-between border border-border bg-card p-4.5 transition-all hover:border-line-strong">
      <div className="min-w-0">
        {/* Top Header */}
        <div className="flex items-start justify-between gap-2.5">
          <div className="flex min-w-0 items-center gap-2.5">
            <div className="flex size-8 shrink-0 items-center justify-center border border-border bg-muted/40 text-foreground">
              <ServiceIcon service={service} className="size-5" />
            </div>
            <div className="min-w-0 flex-1">
              <Link
                href={`/projects/${service.projectId}/services/${service.id}`}
                className="block truncate text-sm font-semibold text-foreground transition-colors hover:text-primary hover:underline"
                title={service.name}
              >
                {service.pinned && (
                  <PushPinIcon
                    className="mr-1 inline size-3 -translate-y-px text-primary"
                    aria-label="Pinned"
                  />
                )}
                {service.name}
              </Link>
              <div className="flex items-center gap-1.5 font-mono text-xs text-muted-foreground">
                <span className="shrink-0 capitalize">
                  {SERVICE_TYPE_LABELS[service.type]}
                </span>
                <span className="text-muted-foreground/60">•</span>
                <span
                  className="flex min-w-0 items-center gap-1 truncate"
                  title={service.targetNodeId}
                >
                  <HardDrivesIcon className="size-3 shrink-0" />
                  <span className="truncate">{service.targetNodeId}</span>
                </span>
              </div>
            </div>
          </div>

          {/* Status Badge */}
          <div
            className={cn(
              "flex shrink-0 items-center gap-1.5 border px-2 py-0.5 font-mono text-xs font-medium transition-colors",
              isRunning
                ? "border-emerald-500/20 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400"
                : isDeploying
                  ? "border-primary/20 bg-primary/10 text-primary"
                  : "border-border bg-muted/40 text-muted-foreground"
            )}
          >
            {isDeploying ? (
              <CircleNotchIcon className="size-3 animate-spin text-primary" />
            ) : (
              <span
                className={cn(
                  "size-1.5",
                  service.status === SERVICE_STATUS.NOT_DEPLOYED ||
                    service.status === SERVICE_STATUS.MAINTENANCE
                    ? statusDotClass(service.status)
                    : activeStatusDotClass(isRunning)
                )}
              />
            )}
            <span className="capitalize">
              {isDeploying ? "Deploying" : service.status}
            </span>
          </div>
        </div>

        {statusReason && (
          <p className="mt-2 text-xs text-destructive">{statusReason}</p>
        )}

        {service.imageCheck?.updateAvailable && (
          <p className="mt-2 text-xs text-amber-700 dark:text-amber-400">
            Update available, checked{" "}
            {formatRelativeTime(service.imageCheck.checkedAt).toLowerCase()}
          </p>
        )}

        {/* Description */}
        <p
          className="mt-2.5 line-clamp-1 text-xs text-muted-foreground"
          title={service.description}
        >
          {service.description}
        </p>

        {!isExternal && (
          <>
            {/* Port & Telemetry Metrics Strip */}
            <div className="mt-3.5 flex flex-wrap items-center gap-2 font-mono text-xs">
              {primaryPort ? (
                <div
                  className="inline-flex items-center gap-1 bg-muted/60 px-1.5 py-0.5 text-xs font-medium text-foreground"
                  title={allPortsTooltip}
                >
                  <span>{formatPortMappingDisplay(primaryPort)}</span>
                  {extraPortsCount > 0 && (
                    <span className="text-xs text-muted-foreground">
                      +{extraPortsCount}
                    </span>
                  )}
                </div>
              ) : (
                <span className="text-xs text-muted-foreground">No ports</span>
              )}

              <span className="text-muted-foreground/60">•</span>

              <span className="text-xs text-muted-foreground">
                <strong className="font-semibold text-foreground">
                  {service.metrics.memoryMb}
                </strong>{" "}
                MB RAM
              </span>

              <span className="text-muted-foreground/60">•</span>

              <span className="text-xs text-muted-foreground">
                <strong className="font-semibold text-foreground">
                  {service.metrics.cpuPercent}%
                </strong>{" "}
                CPU
              </span>
            </div>

            {/* Last Deployment Meta */}
            <div className="mt-2.5 flex items-center gap-1.5 font-mono text-xs text-muted-foreground">
              <GitCommitIcon className="size-3 shrink-0 text-muted-foreground" />
              <span
                className="font-semibold text-foreground"
                title={service.lastDeployment.commitHash}
              >
                {formatCommitHash(service.lastDeployment.commitHash)}
              </span>
              <span className="text-muted-foreground/60">•</span>
              <span className="truncate">
                {service.lastDeployment.startedAt}
              </span>
            </div>
          </>
        )}
      </div>

      {deployError && (
        <p role="alert" className="mt-3 text-xs text-destructive">
          {deployError}
        </p>
      )}

      {/* Footer Actions */}
      <div className="mt-4 flex items-center justify-between border-t border-border pt-3">
        {isExternal ? (
          <span />
        ) : (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={isDeploying}
            onClick={handleDeploy}
          >
            {isDeploying ? (
              <>
                <CircleNotchIcon className="animate-spin text-primary" />
                <span>Deploying...</span>
              </>
            ) : (
              <>
                <RocketLaunchIcon />
                <span>Deploy</span>
              </>
            )}
          </Button>
        )}

        <div className="flex items-center gap-1">
          <Link
            href={`/projects/${service.projectId}/services/${service.id}`}
            className={buttonVariants({ variant: "ghost", size: "sm" })}
          >
            <span>Console</span>
            <ArrowRightIcon />
          </Link>

          {onDelete && (
            <ActionsMenu
              label={`Actions for ${service.name}`}
              actions={[
                {
                  label: "Delete Service",
                  icon: TrashIcon,
                  onClick: () => onDelete(service.id),
                  destructive: true,
                },
              ]}
            />
          )}
        </div>
      </div>
    </div>
  )
}

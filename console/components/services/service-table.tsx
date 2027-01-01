"use client"

import * as React from "react"
import Link from "next/link"
import {
  CircleNotchIcon,
  RocketLaunchIcon,
  TrashIcon,
} from "@phosphor-icons/react"

import { RowActions } from "@/components/ui/actions-menu"
import { ServiceIcon } from "@/components/ui/service-icon"
import { formatRelativeTime } from "@/lib/adapters"
import { serviceStatusReason } from "@/lib/service-status"
import { usePlatformData } from "@/context/platform-data-context"
import {
  SERVICE_STATUS,
  SERVICE_TYPE,
  SERVICE_TYPE_LABELS,
  type ProjectService,
} from "@/types/platform"
import { activeStatusDotClass, statusDotClass } from "@/lib/status"
import { failureMessage } from "@/lib/failure"
import { formatPortMappingDisplay } from "@/lib/ports"
import { cn } from "@/lib/utils"

interface ServiceTableProps {
  services: ProjectService[]
  onDelete?: (id: string) => void
}

export function ServiceTable({ services, onDelete }: ServiceTableProps) {
  const { triggerDeploy, activeDeployingId, nodes } = usePlatformData()
  const [deployError, setDeployError] = React.useState("")
  const handleDeploy = async (service: ProjectService) => {
    setDeployError("")
    try {
      await triggerDeploy(service.id)
    } catch (err) {
      setDeployError(failureMessage(`deploy ${service.name}`, err))
    }
  }

  return (
    <div className="tk-enter overflow-x-auto border border-border bg-card">
      {deployError && (
        <p role="alert" className="px-4 py-3 text-xs text-destructive">
          {deployError}
        </p>
      )}
      <table className="w-full text-left text-xs">
        <thead className="border-b border-border tk-label text-muted-foreground">
          <tr>
            <th className="px-4 py-3">Service</th>
            <th className="hidden px-4 py-3 lg:table-cell">Type</th>
            <th className="px-4 py-3">Status</th>
            <th className="hidden px-4 py-3 md:table-cell">Node</th>
            <th className="hidden px-4 py-3 xl:table-cell">Ports</th>
            <th className="hidden px-4 py-3 xl:table-cell">RAM</th>
            <th className="hidden px-4 py-3 lg:table-cell">Last Deployed</th>
            <th className="px-4 py-3 text-right">Actions</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-border">
          {services.map((service) => {
            const isDeploying =
              activeDeployingId === service.id ||
              service.status === SERVICE_STATUS.DEPLOYING
            const isRunning = service.status === SERVICE_STATUS.RUNNING

            return (
              <tr
                key={service.id}
                className="transition-colors hover:bg-muted/20"
              >
                <td
                  className="px-4 py-3 font-medium"
                  aria-label={`Service ${service.name}`}
                >
                  <div className="flex items-center gap-2.5">
                    <div className="flex size-7 shrink-0 items-center justify-center border border-border bg-muted/40 text-foreground">
                      <ServiceIcon service={service} className="size-4" />
                    </div>
                    <div>
                      <Link
                        href={`/projects/${service.projectId}/services/${service.id}`}
                        className="font-semibold text-foreground hover:underline"
                      >
                        {service.name}
                      </Link>
                      <div className="font-mono text-xs text-muted-foreground">
                        {service.slug}
                      </div>
                    </div>
                  </div>
                </td>

                <td className="hidden px-4 py-3 lg:table-cell">
                  <span className="bg-muted px-2 py-0.5 tk-label">
                    {SERVICE_TYPE_LABELS[service.type]}
                  </span>
                </td>

                <td
                  className="px-4 py-3"
                  aria-label={`Status ${service.status}`}
                >
                  <div className="inline-flex items-center gap-1.5 border border-border bg-muted/40 px-2 py-0.5 font-mono text-xs">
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
                  {serviceStatusReason(service, nodes) && (
                    <p className="mt-1 text-xs text-destructive">
                      {serviceStatusReason(service, nodes)}
                    </p>
                  )}
                  {service.imageCheck?.updateAvailable && (
                    <p className="mt-1 text-xs text-amber-700 dark:text-amber-400">
                      Update available, checked{" "}
                      {formatRelativeTime(
                        service.imageCheck.checkedAt
                      ).toLowerCase()}
                    </p>
                  )}
                </td>

                <td className="hidden px-4 py-3 font-mono text-muted-foreground md:table-cell">
                  <span className="text-foreground">
                    {service.targetNodeId}
                  </span>
                </td>

                <td className="hidden px-4 py-3 font-mono text-muted-foreground xl:table-cell">
                  {service.portMappings.length > 0 ? (
                    <span className="text-foreground">
                      {service.portMappings
                        .map((p) => formatPortMappingDisplay(p))
                        .join(", ")}
                    </span>
                  ) : (
                    "None"
                  )}
                </td>

                <td className="hidden px-4 py-3 font-mono text-foreground xl:table-cell">
                  {service.type === SERVICE_TYPE.EXTERNAL
                    ? "None"
                    : `${service.metrics.memoryMb} MB`}
                </td>

                <td className="hidden px-4 py-3 font-mono text-muted-foreground lg:table-cell">
                  {service.lastDeployment.startedAt}
                </td>

                <td className="px-4 py-3 text-right whitespace-nowrap">
                  <RowActions
                    name={service.name}
                    actions={[
                      ...(service.type === SERVICE_TYPE.EXTERNAL
                        ? []
                        : [
                            {
                              label: "Deploy",
                              icon: RocketLaunchIcon,
                              onClick: () => void handleDeploy(service),
                              disabled: isDeploying,
                            },
                          ]),
                      ...(onDelete
                        ? [
                            {
                              label: "Delete Service",
                              icon: TrashIcon,
                              onClick: () => onDelete(service.id),
                              destructive: true,
                            },
                          ]
                        : []),
                    ]}
                  />
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

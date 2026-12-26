import { CircleNotchIcon } from "@phosphor-icons/react"

import { StatusDot } from "@/components/ui/timeline"
import { formatCommitHash } from "@/lib/adapters"
import { getDeploymentStatusMeta } from "@/lib/status"
import { cn } from "@/lib/utils"
import {
  DEPLOYMENT_STATUS,
  type DeploymentRecord,
  type DeploymentStatus,
} from "@/types/platform"

/** The dot of a deployment, or a spinner while it runs. */
export function DeploymentDot({ status }: { status: DeploymentStatus }) {
  return status === DEPLOYMENT_STATUS.BUILDING ? (
    <CircleNotchIcon
      aria-hidden="true"
      className="size-[18px] shrink-0 animate-spin text-muted-foreground"
    />
  ) : (
    <StatusDot dotClass={getDeploymentStatusMeta(status).dotClass} />
  )
}

export function DeploymentStatusText({ status }: { status: DeploymentStatus }) {
  return (
    <span
      className={cn(
        status === DEPLOYMENT_STATUS.FAILED
          ? "text-destructive"
          : "text-foreground"
      )}
    >
      {getDeploymentStatusMeta(status).label}
    </span>
  )
}

export function DeploymentSource({ dep }: { dep: DeploymentRecord }) {
  return (
    <>
      <span className="font-mono">{formatCommitHash(dep.commitHash)}</span>
      <span className="max-sm:hidden">{dep.branch || "main"}</span>
      <span className="max-sm:hidden">by {dep.triggerBy}</span>
    </>
  )
}

import { ApiError } from "@/lib/api"
import {
  DEPLOYMENT_STATUS,
  NODE_STATUS,
  SERVICE_STATUS,
  type DeploymentRecord,
  type DeploymentStatus,
  type NodeStatus,
  type ServiceStatus,
} from "@/types/platform"

export function activeStatusDotClass(isActive: boolean) {
  return isActive ? "animate-pulse bg-emerald-500" : "bg-destructive"
}

export function statusDotClass(status: NodeStatus | ServiceStatus) {
  switch (status) {
    case NODE_STATUS.ONLINE:
    case SERVICE_STATUS.RUNNING:
      return "bg-emerald-500"
    case NODE_STATUS.DEGRADED:
    case SERVICE_STATUS.DEPLOYING:
      return "bg-amber-500"
    case SERVICE_STATUS.MAINTENANCE:
      return "bg-sky-500"
    case SERVICE_STATUS.STOPPED:
      return "bg-muted-foreground"
    case NODE_STATUS.OFFLINE:
    case SERVICE_STATUS.FAILED:
      return "bg-destructive"
    default:
      return "bg-muted-foreground"
  }
}

export type DeploymentStatusTone =
  | "success"
  | "neutral"
  | "progress"
  | "warning"
  | "error"

export interface DeploymentStatusMeta {
  status: DeploymentStatus
  label: string
  tone: DeploymentStatusTone
  badgeClass: string
  dotClass: string
  isRollbackEligible: boolean
}

export const DEPLOYMENT_STATUS_FILTER_OPTIONS: ReadonlyArray<{
  value: "all" | DeploymentStatus
  label: string
}> = [
  { value: "all", label: "All" },
  { value: DEPLOYMENT_STATUS.SUCCESS, label: "Live" },
  { value: DEPLOYMENT_STATUS.SUPERSEDED, label: "Superseded" },
  { value: DEPLOYMENT_STATUS.FAILED, label: "Failed" },
  { value: DEPLOYMENT_STATUS.ROLLED_BACK, label: "Rolled back" },
  { value: DEPLOYMENT_STATUS.CANCELLED, label: "Cancelled" },
  { value: DEPLOYMENT_STATUS.SKIPPED, label: "Skipped" },
]

export function normalizeDeploymentStatus(
  status?: string | null
): DeploymentStatus {
  const normalized = (status ?? "").trim().toLowerCase()
  switch (normalized) {
    case "live":
    case "healthy":
    case DEPLOYMENT_STATUS.SUCCESS:
      return DEPLOYMENT_STATUS.SUCCESS
    case DEPLOYMENT_STATUS.SUPERSEDED:
      return DEPLOYMENT_STATUS.SUPERSEDED
    case DEPLOYMENT_STATUS.FAILED:
    case "error":
    case "failed_rolled_back":
      return DEPLOYMENT_STATUS.FAILED
    case DEPLOYMENT_STATUS.ROLLED_BACK:
      return DEPLOYMENT_STATUS.ROLLED_BACK
    case DEPLOYMENT_STATUS.CANCELLED:
    case "canceled":
      return DEPLOYMENT_STATUS.CANCELLED
    case DEPLOYMENT_STATUS.SKIPPED:
      return DEPLOYMENT_STATUS.SKIPPED
    case "queued":
    case DEPLOYMENT_STATUS.BUILDING:
    case "deploying":
      return DEPLOYMENT_STATUS.BUILDING
    case DEPLOYMENT_STATUS.PENDING:
    default:
      return DEPLOYMENT_STATUS.PENDING
  }
}

export function getDeploymentStatusMeta(
  status?: string | null
): DeploymentStatusMeta {
  const normalized = normalizeDeploymentStatus(status)
  switch (normalized) {
    case DEPLOYMENT_STATUS.SUCCESS:
      return {
        status: DEPLOYMENT_STATUS.SUCCESS,
        label: "Live",
        tone: "success",
        badgeClass: "border-emerald-500/30 bg-emerald-500/10 text-emerald-500",
        dotClass: "bg-emerald-500",
        isRollbackEligible: true,
      }
    case DEPLOYMENT_STATUS.SUPERSEDED:
      return {
        status: DEPLOYMENT_STATUS.SUPERSEDED,
        label: "Superseded",
        tone: "neutral",
        badgeClass: "border-border bg-muted/60 text-muted-foreground",
        dotClass: "bg-muted-foreground/70",
        isRollbackEligible: true,
      }
    case DEPLOYMENT_STATUS.BUILDING:
      return {
        status: DEPLOYMENT_STATUS.BUILDING,
        label: "Deploying",
        tone: "progress",
        badgeClass: "border-primary/40 bg-primary/10 text-primary",
        dotClass: "bg-primary",
        isRollbackEligible: false,
      }
    case DEPLOYMENT_STATUS.ROLLED_BACK:
      return {
        status: DEPLOYMENT_STATUS.ROLLED_BACK,
        label: "Rolled back",
        tone: "warning",
        badgeClass: "border-amber-500/40 bg-amber-500/10 text-amber-500",
        dotClass: "bg-amber-500",
        isRollbackEligible: false,
      }
    case DEPLOYMENT_STATUS.CANCELLED:
      return {
        status: DEPLOYMENT_STATUS.CANCELLED,
        label: "Cancelled",
        tone: "neutral",
        badgeClass:
          "border-slate-500/30 bg-slate-500/10 text-slate-600 dark:text-slate-400",
        dotClass: "bg-slate-400",
        isRollbackEligible: false,
      }
    case DEPLOYMENT_STATUS.SKIPPED:
      return {
        status: DEPLOYMENT_STATUS.SKIPPED,
        label: "Skipped",
        tone: "neutral",
        badgeClass:
          "border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-400",
        dotClass: "bg-amber-500/80",
        isRollbackEligible: false,
      }
    case DEPLOYMENT_STATUS.FAILED:
      return {
        status: DEPLOYMENT_STATUS.FAILED,
        label: "Failed",
        tone: "error",
        badgeClass: "border-rose-500/40 bg-rose-500/10 text-rose-500",
        dotClass: "bg-rose-500",
        isRollbackEligible: false,
      }
    case DEPLOYMENT_STATUS.PENDING:
    default: {
      const raw = (status ?? "").trim()
      const isExplicitPending =
        !raw || raw.toLowerCase() === DEPLOYMENT_STATUS.PENDING
      return {
        status: DEPLOYMENT_STATUS.PENDING,
        label: isExplicitPending ? "Pending" : "Unknown",
        tone: "neutral",
        badgeClass: "border-border bg-muted/50 text-muted-foreground",
        dotClass: "bg-muted-foreground/60",
        isRollbackEligible: false,
      }
    }
  }
}

export function canRollbackDeployment(
  deployment: Pick<DeploymentRecord, "id" | "status">,
  options: { activeDeploymentId?: string; isDeploying?: boolean } = {}
): boolean {
  if (!deployment.id || options.isDeploying) return false
  if (
    options.activeDeploymentId &&
    deployment.id === options.activeDeploymentId
  ) {
    return false
  }
  return getDeploymentStatusMeta(deployment.status).isRollbackEligible
}

export function canCancelDeployment(
  deployment: Pick<DeploymentRecord, "id" | "status" | "rawStatus">
): boolean {
  if (!deployment.id) return false
  if (deployment.status === DEPLOYMENT_STATUS.BUILDING) return true
  const raw = (deployment.rawStatus ?? "").trim().toLowerCase()
  return raw === "queued" || raw === "building" || raw === "deploying"
}

export function formatCancelDeploymentError(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 404) {
      return "Deployment not found. It may have been removed."
    }
    if (error.status === 409) {
      return (
        error.message ||
        "This deployment has already finished and can no longer be cancelled."
      )
    }
    return error.message || `Cancel failed (HTTP ${error.status}).`
  }
  if (error instanceof Error && error.message) {
    return error.message
  }
  return "Failed to cancel deployment. Please try again."
}

export function formatRollbackError(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 404) {
      return "Deployment not found. It may have been removed or pruned."
    }
    if (error.status === 400) {
      return (
        error.message ||
        "Cannot roll back to this deployment. Only verified or superseded releases can be restored."
      )
    }
    return error.message || `Rollback failed (HTTP ${error.status}).`
  }
  if (error instanceof Error && error.message) {
    return error.message
  }
  return "Rollback failed. Please try again."
}

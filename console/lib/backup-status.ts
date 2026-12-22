import { formatRelativeTime } from "@/lib/adapters"
import type { ApiBackupHealth, ApiBackupStatus } from "@/lib/api"

const isProblem = (health: ApiBackupHealth) =>
  health.state !== "ok" && health.state !== "none"

export function hasBackupProblem(status: ApiBackupStatus | undefined): boolean {
  return status
    ? isProblem(status.snapshot) || status.services.some(isProblem)
    : false
}

export interface BackupSummary {
  /** Age of the last backup that worked. */
  age: string
  /** What is wrong, or "". */
  problem: string
}

export function describeBackup(health: ApiBackupHealth): BackupSummary {
  const problems: Record<ApiBackupHealth["state"], string> = {
    failed: `Failed ${formatRelativeTime(health.failedAt).toLowerCase()}`,
    never: "No backup has succeeded yet",
    stale: "Overdue",
    copy_failed: "S3 upload failed",
    ok: "",
    none: "",
  }
  return {
    age: health.lastSuccessAt
      ? formatRelativeTime(health.lastSuccessAt)
      : "Never",
    problem: problems[health.state],
  }
}

/** Problems first, then by name. */
export function sortBackups(
  services: ApiBackupStatus["services"]
): ApiBackupStatus["services"] {
  return [...services].sort(
    (a, b) =>
      Number(isProblem(b)) - Number(isProblem(a)) ||
      a.serviceName.localeCompare(b.serviceName)
  )
}

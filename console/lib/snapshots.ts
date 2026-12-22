import type { ClusterSnapshot } from "@/types/platform"

const ORIGIN = {
  manual: "Manual",
  scheduled: "Scheduled",
  pre_update: "Before an update",
} as const

export function snapshotOrigin(
  snapshot: Pick<ClusterSnapshot, "origin" | "label">
): string {
  // The label of a pre-update snapshot already says so, and in more detail.
  const text = snapshot.label || (snapshot.origin && ORIGIN[snapshot.origin])
  return text ? text.charAt(0).toUpperCase() + text.slice(1) : ""
}

export function snapshotLocation(
  snapshot: Pick<ClusterSnapshot, "locations">
): string {
  const local = snapshot.locations.includes("local")
  const s3 = snapshot.locations.includes("s3")
  if (local && s3) return "This server and S3"
  if (s3) return "S3"
  return local ? "This server" : "No copy left"
}

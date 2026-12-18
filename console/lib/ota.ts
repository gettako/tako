import type { ApiOtaNodeState, ApiOtaRun } from "@/lib/api"

export const OTA_NODE_LABEL: Record<ApiOtaNodeState, string> = {
  pending: "Waiting",
  updating: "Updating",
  succeeded: "Updated",
  failed: "Failed",
  rolled_back: "Rolled back",
  skipped: "Skipped",
}

export function isOtaRunning(run: ApiOtaRun | null | undefined): boolean {
  return run?.state === "running"
}

/** The node the run is working on, or the one it stopped at. */
export function otaCurrentNode(run: ApiOtaRun) {
  return (
    run.nodes.find((n) => n.state === "updating") ??
    run.nodes.find((n) => n.state === "failed" || n.state === "rolled_back")
  )
}

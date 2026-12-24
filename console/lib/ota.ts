import type {
  ApiChannel,
  ApiChannelInfo,
  ApiChannelOption,
  ApiOtaNodeState,
  ApiOtaRun,
} from "@/lib/api"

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

/** The option for the channel picked in the dialog, or undefined when it is the one the cluster runs. */
export function channelMove(
  info: ApiChannelInfo | null,
  picked: ApiChannel | null
): ApiChannelOption | undefined {
  if (!info || !picked || picked === info.channel) return undefined
  return info.options.find((o) => o.channel === picked)
}

/** A move the server refuses, or one that still waits for the operator's confirmation, cannot start. */
export function channelMoveBlocked(
  move: ApiChannelOption | undefined,
  confirmed: boolean
): boolean {
  if (!move) return false
  return !move.allowed || (!!move.requiresConfirmation && !confirmed)
}

/** How far a run is, such as "7 of 12 updated, 1 failed, 4 skipped". */
export function otaSummary(run: ApiOtaRun): string {
  const count = (state: ApiOtaNodeState) =>
    run.nodes.filter((n) => n.state === state).length
  return [
    `${count("succeeded")} of ${run.nodes.length} updated`,
    ...(["failed", "rolled_back", "skipped"] as const)
      .filter((state) => count(state) > 0)
      .map((state) => `${count(state)} ${OTA_NODE_LABEL[state].toLowerCase()}`),
  ].join(", ")
}

/** The nodes to look at now; the rest only counts. */
export function otaNodesToShow(run: ApiOtaRun) {
  return run.nodes.filter((n) =>
    ["updating", "failed", "rolled_back"].includes(n.state)
  )
}

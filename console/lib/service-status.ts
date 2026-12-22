import { formatRelativeTime } from "@/lib/adapters"
import {
  DEPLOYMENT_STATUS,
  DEPLOYMENT_STEP_STATUS,
  NODE_STATUS,
  SERVICE_STATUS,
  type ClusterNode,
  type ProjectService,
} from "@/types/platform"

const HOUR_MS = 60 * 60 * 1000

/**
 * Names the container that restarted most, if a restart is recent (last hour) or one of several in
 * the last day. Docker's count never resets, so an old restart alone is not worth a flag.
 */
function restartReason(
  containers: ProjectService["containerRuntime"]
): string | null {
  const flagged = (containers ?? [])
    .filter((c) => {
      if (c.restartCount < 1 || !c.finishedAt) return false
      const age = Date.now() - new Date(c.finishedAt).getTime()
      return age < HOUR_MS || (c.restartCount >= 3 && age < 24 * HOUR_MS)
    })
    .sort((a, b) => b.restartCount - a.restartCount)
  if (flagged.length === 0) return null

  const worst = flagged[0]
  const subject =
    (containers?.length ?? 0) > 1 ? `${worst.name} restarted` : "Restarted"
  const times =
    worst.restartCount === 1 ? "once" : `${worst.restartCount} times`
  return `${subject} ${times}, last exit ${formatRelativeTime(worst.finishedAt)}`
}

/**
 * Whether a service that should run has a container that does not: it is restarting or fails its
 * health check. Between two restarts a crashing container reads as running, so one that keeps
 * restarting still counts for a while after its last exit.
 */
export function hasFailingContainer(
  service: Pick<
    ProjectService,
    "status" | "containerState" | "containerHealth" | "containerRuntime"
  >
): boolean {
  if (service.status !== SERVICE_STATUS.RUNNING) return false
  const failing = (state?: string, health?: string) =>
    state === "restarting" || health === "unhealthy"
  return (
    failing(service.containerState, service.containerHealth) ||
    (service.containerRuntime ?? []).some(
      (c) =>
        failing(c.state, c.health) ||
        (c.restartCount >= 3 &&
          !!c.finishedAt &&
          Date.now() - new Date(c.finishedAt).getTime() < 5 * 60 * 1000)
    )
  )
}

/**
 * One line saying why a service is in the state it shows, from what the API already carries:
 * its node, its last deployment and its memory kills. Null when there is nothing to add.
 */
export function serviceStatusReason(
  service: Pick<
    ProjectService,
    | "status"
    | "targetNodeId"
    | "lastDeployment"
    | "oomKills"
    | "containerState"
    | "containerHealth"
    | "containerRuntime"
  >,
  nodes: Pick<ClusterNode, "id" | "name" | "status">[]
): string | null {
  const node = nodes.find((n) => n.id === service.targetNodeId)
  if (node?.status === NODE_STATUS.OFFLINE) {
    return `${node.name} is offline`
  }

  if (service.containerState === "restarting") {
    return "Container is restarting"
  }
  if (service.containerHealth === "unhealthy") {
    return "Health check is failing"
  }

  if (service.status !== SERVICE_STATUS.RUNNING) {
    const last = service.lastDeployment
    if (last?.status === DEPLOYMENT_STATUS.FAILED) {
      const step = last.steps?.find(
        (s) => s.status === DEPLOYMENT_STEP_STATUS.FAILED
      )
      return step ? `Last deploy failed at ${step.name}` : "Last deploy failed"
    }
    if (last?.status === DEPLOYMENT_STATUS.ROLLED_BACK) {
      return "Last deploy was rolled back"
    }
  }

  if (service.oomKills) {
    return `Out of memory ${service.oomKills} ${service.oomKills === 1 ? "time" : "times"} in the last 24 hours`
  }
  return restartReason(service.containerRuntime)
}

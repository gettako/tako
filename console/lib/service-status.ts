import { formatRelativeTime } from "@/lib/adapters"
import {
  DEPLOYMENT_STATUS,
  DEPLOYMENT_STEP_STATUS,
  NODE_STATUS,
  SERVICE_STATUS,
  SERVICE_TYPE,
  type ClusterNode,
  type ProjectService,
} from "@/types/platform"

const HOUR_MS = 60 * 60 * 1000

type Runtime = NonNullable<ProjectService["containerRuntime"]>[number]

/** Whether the last run ended in an error. A worker that recycles itself exits with 0. */
const crashed = (c: Runtime) => c.exitCode !== 0 || c.oomKilled

/**
 * Says which container keeps restarting, or crashed in the last hour, or did so repeatedly in the
 * last day. Docker's count covers the whole life of a container, so it is not shown.
 */
function restartReason(
  service: Pick<ProjectService, "containerRuntime" | "health">
): string | null {
  if (service.health?.state === "restarting") {
    return service.health.detail || "Container keeps restarting"
  }
  const containers = service.containerRuntime ?? []
  const exitedAt = (c: Runtime) => new Date(c.finishedAt ?? 0).getTime()
  const latest = containers
    .filter((c) => {
      if (c.restartCount < 1 || !c.finishedAt || !crashed(c)) return false
      const age = Date.now() - exitedAt(c)
      return age < HOUR_MS || (c.restartCount >= 3 && age < 24 * HOUR_MS)
    })
    .sort((a, b) => exitedAt(b) - exitedAt(a))[0]
  if (!latest) return null

  const subject =
    containers.length > 1 ? `${latest.name} restarted` : "Restarted"
  const cause = latest.oomKilled
    ? "out of memory"
    : `exit code ${latest.exitCode}`
  return `${subject}, ${cause}, ${formatRelativeTime(latest.finishedAt)}`
}

/**
 * Whether a service that should run has a container that does not: it is restarting or fails its
 * health check. Between two restarts a crashing container reads as running, so the server's
 * health decides on a crash loop. It has none in its first minutes; the last exit stands in then.
 */
export function hasFailingContainer(
  service: Pick<
    ProjectService,
    | "status"
    | "containerState"
    | "containerHealth"
    | "containerRuntime"
    | "health"
  >
): boolean {
  if (service.status !== SERVICE_STATUS.RUNNING) return false
  const failing = (state?: string, health?: string) =>
    state === "restarting" || health === "unhealthy"
  return (
    failing(service.containerState, service.containerHealth) ||
    service.health?.state === "restarting" ||
    (service.containerRuntime ?? []).some(
      (c) =>
        failing(c.state, c.health) ||
        (!service.health &&
          crashed(c) &&
          c.restartCount >= 3 &&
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
    | "type"
    | "status"
    | "targetNodeId"
    | "lastDeployment"
    | "oomKills"
    | "containerState"
    | "containerHealth"
    | "containerRuntime"
    | "health"
  >,
  nodes: Pick<ClusterNode, "id" | "name" | "status">[]
): string | null {
  const node = nodes.find((n) => n.id === service.targetNodeId)
  if (node?.status === NODE_STATUS.OFFLINE) {
    return `${node.name} is offline`
  }

  if (service.type === SERVICE_TYPE.EXTERNAL) {
    return service.status === SERVICE_STATUS.FAILED
      ? (service.health?.detail ?? null)
      : null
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
  return restartReason(service)
}

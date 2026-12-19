import {
  DEPLOYMENT_STATUS,
  DEPLOYMENT_STEP_STATUS,
  NODE_STATUS,
  SERVICE_STATUS,
  type ClusterNode,
  type ProjectService,
} from "@/types/platform"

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
  return null
}

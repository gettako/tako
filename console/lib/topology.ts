import type { ClusterNode, Project, ProjectService } from "@/types/platform"

export interface ServiceGroup {
  projectId: string
  projectName: string
  services: ProjectService[]
}

/** Services grouped by project, both in name order so the layout never moves. */
export function groupByProject(
  services: ProjectService[],
  projects: Pick<Project, "id" | "name">[]
): ServiceGroup[] {
  const names = new Map(projects.map((p) => [p.id, p.name]))
  const groups = new Map<string, ServiceGroup>()
  for (const service of services) {
    const id = service.projectId
    const group = groups.get(id) ?? {
      projectId: id,
      projectName: names.get(id) ?? "Unknown project",
      services: [],
    }
    group.services.push(service)
    groups.set(id, group)
  }
  for (const group of groups.values()) {
    group.services.sort((a, b) => a.name.localeCompare(b.name))
  }
  return [...groups.values()].sort((a, b) =>
    a.projectName.localeCompare(b.projectName)
  )
}

/** What the node's ingress does with the domains of the services on it. */
export function describeIngress(
  node: Pick<ClusterNode, "ingressStatus" | "agentConnected">,
  services: Pick<ProjectService, "domains">[]
): string {
  const count = services.reduce((n, s) => n + (s.domains?.length ?? 0), 0)
  const domains =
    count === 0 ? "no domains" : `${count} domain${count === 1 ? "" : "s"}`
  // The last report says nothing about a node that stopped reporting.
  if (!node.agentConnected) return `Ingress unknown, ${domains}`
  if (node.ingressStatus === "disabled" || node.ingressStatus === "degraded") {
    return count === 0 ? "No domains" : `${domains} not routed`
  }
  return `Ingress active, routes ${domains}`
}

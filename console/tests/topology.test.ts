import { describe, expect, test } from "bun:test"

import { describeIngress, groupByProject } from "@/lib/topology"
import type { ProjectService } from "@/types/platform"

const service = (name: string, projectId: string, domains = 0) =>
  ({
    id: name,
    name,
    projectId,
    domains: Array.from({ length: domains }, (_, i) => ({ domain: `${i}` })),
  }) as unknown as ProjectService

describe("topology", () => {
  test("groups by project in name order whatever order the API uses", () => {
    const projects = [
      { id: "2", name: "Shop" },
      { id: "1", name: "Blog" },
    ]
    const services = [
      service("web", "2"),
      service("db", "2"),
      service("cms", "1"),
    ]
    const shape = (list: ProjectService[]) =>
      groupByProject(list, projects).map((g) => [
        g.projectName,
        g.services.map((s) => s.name),
      ])
    expect(shape(services)).toEqual([
      ["Blog", ["cms"]],
      ["Shop", ["db", "web"]],
    ])
    expect(shape([...services].reverse())).toEqual(shape(services))
  })

  test("says whether the domains on a node are routed", () => {
    const services = [service("a", "1", 2), service("b", "1", 1)]
    const on = { ingressStatus: "active", agentConnected: true } as const
    const down = { ingressStatus: "degraded", agentConnected: true } as const
    expect(describeIngress(on, services)).toBe(
      "Ingress active, routes 3 domains"
    )
    expect(describeIngress(down, services)).toBe("3 domains not routed")
    expect(describeIngress(down, [])).toBe("No domains")
    expect(describeIngress({ ...on, agentConnected: false }, services)).toBe(
      "Ingress unknown, 3 domains"
    )
  })
})

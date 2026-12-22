import { describe, expect, it } from "bun:test"

import { hasFailingContainer, serviceStatusReason } from "@/lib/service-status"
import type { DeploymentRecord } from "@/types/platform"

const nodes = [
  { id: "n1", name: "edge-1", status: "online" as const },
  { id: "n2", name: "edge-2", status: "offline" as const },
]

const deploy = (
  status: DeploymentRecord["status"],
  failedStep?: string
): DeploymentRecord =>
  ({
    status,
    steps: failedStep
      ? [
          { name: "Clone", status: "success" },
          { name: failedStep, status: "failed" },
        ]
      : [],
  }) as unknown as DeploymentRecord

const svc = (over: Record<string, unknown>) =>
  ({
    status: "running",
    targetNodeId: "n1",
    lastDeployment: deploy("success"),
    ...over,
  }) as Parameters<typeof serviceStatusReason>[0]

describe("serviceStatusReason", () => {
  it("reports a restarting container and a failing health check", () => {
    expect(
      serviceStatusReason(svc({ containerState: "restarting" }), nodes)
    ).toBe("Container is restarting")
    expect(
      serviceStatusReason(svc({ containerHealth: "unhealthy" }), nodes)
    ).toBe("Health check is failing")
  })

  it("says nothing for a healthy service", () => {
    expect(serviceStatusReason(svc({}), nodes)).toBeNull()
  })

  it("flags a recent or repeated restart and names the worst container", () => {
    const ago = (minutes: number) =>
      new Date(Date.now() - minutes * 60_000).toISOString()
    const container = (name: string, restartCount: number, exited: number) => ({
      name,
      restartCount,
      exitCode: 1,
      oomKilled: false,
      finishedAt: ago(exited),
    })
    const reason = (...containerRuntime: ReturnType<typeof container>[]) =>
      serviceStatusReason(svc({ containerRuntime }), nodes)

    expect(reason(container("web", 1, 5))).toBe(
      "Restarted once, last exit 5m ago"
    )
    expect(reason(container("web", 1, 5), container("worker", 9, 120))).toBe(
      "worker restarted 9 times, last exit 2h ago"
    )
    expect(reason(container("web", 1, 120))).toBeNull()
    expect(reason(container("web", 9, 60 * 48))).toBeNull()
    expect(reason(container("web", 0, 5))).toBeNull()
  })

  it("names an offline node first", () => {
    expect(
      serviceStatusReason(
        svc({
          targetNodeId: "n2",
          status: "failed",
          lastDeployment: deploy("failed", "Build"),
        }),
        nodes
      )
    ).toBe("edge-2 is offline")
  })

  it("names the step a failed deploy stopped at", () => {
    expect(
      serviceStatusReason(
        svc({ status: "failed", lastDeployment: deploy("failed", "Build") }),
        nodes
      )
    ).toBe("Last deploy failed at Build")
    expect(
      serviceStatusReason(
        svc({ status: "failed", lastDeployment: deploy("failed") }),
        nodes
      )
    ).toBe("Last deploy failed")
  })

  it("does not blame a failed deploy while the service runs", () => {
    expect(
      serviceStatusReason(
        svc({ lastDeployment: deploy("failed", "Build") }),
        nodes
      )
    ).toBeNull()
  })

  it("reports rollbacks and memory kills", () => {
    expect(
      serviceStatusReason(
        svc({ status: "stopped", lastDeployment: deploy("rolled_back") }),
        nodes
      )
    ).toBe("Last deploy was rolled back")
    expect(serviceStatusReason(svc({ oomKills: 1 }), nodes)).toBe(
      "Out of memory 1 time in the last 24 hours"
    )
    expect(serviceStatusReason(svc({ oomKills: 3 }), nodes)).toContain(
      "3 times"
    )
  })
})

describe("hasFailingContainer", () => {
  const container = (over: object) => ({
    name: "web",
    restartCount: 0,
    exitCode: 0,
    oomKilled: false,
    ...over,
  })
  const ago = (minutes: number) =>
    new Date(Date.now() - minutes * 60_000).toISOString()

  it("notices one failing container among healthy ones", () => {
    const among = (over: object) =>
      hasFailingContainer(
        svc({ containerRuntime: [container({}), container(over)] })
      )
    expect(among({ state: "restarting" })).toBe(true)
    expect(among({ health: "unhealthy" })).toBe(true)
    // Up for a moment between two crashes.
    expect(
      among({ state: "running", restartCount: 100, finishedAt: ago(1) })
    ).toBe(true)
    expect(
      among({ state: "running", restartCount: 100, finishedAt: ago(30) })
    ).toBe(false)
    expect(
      among({ state: "running", restartCount: 1, finishedAt: ago(1) })
    ).toBe(false)
  })

  it("leaves out services that are not meant to run or already count as failed", () => {
    const restarting = { containerState: "restarting" }
    expect(hasFailingContainer(svc(restarting))).toBe(true)
    for (const status of ["stopped", "failed", "deploying"]) {
      expect(hasFailingContainer(svc({ ...restarting, status }))).toBe(false)
    }
  })
})

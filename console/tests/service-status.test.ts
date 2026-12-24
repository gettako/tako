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

const ago = (minutes: number) =>
  new Date(Date.now() - minutes * 60_000).toISOString()

const runtime = (over: object) => ({
  name: "web",
  state: "running",
  restartCount: 0,
  exitCode: 0,
  oomKilled: false,
  ...over,
})

/** Up for an hour, exited with 0 two minutes ago, and back at once. */
const recycled = runtime({
  name: "worker",
  restartCount: 160,
  finishedAt: ago(2),
  startedAt: ago(2),
})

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

  // #402
  it("flags a recent or repeated crash without Docker's lifetime count", () => {
    const reason = (...containerRuntime: ReturnType<typeof runtime>[]) =>
      serviceStatusReason(svc({ containerRuntime }), nodes)
    const crash = (name: string, restartCount: number, exited: number) =>
      runtime({ name, restartCount, exitCode: 1, finishedAt: ago(exited) })

    expect(reason(crash("web", 1, 5))).toBe("Restarted, exit code 1, 5m ago")
    expect(reason(runtime({}), crash("worker", 9, 120))).toBe(
      "worker restarted, exit code 1, 2h ago"
    )
    expect(reason(crash("web", 90, 120), crash("worker", 1, 5))).toBe(
      "worker restarted, exit code 1, 5m ago"
    )
    expect(
      reason(
        runtime({
          restartCount: 1,
          exitCode: 137,
          oomKilled: true,
          finishedAt: ago(5),
        })
      )
    ).toBe("Restarted, out of memory, 5m ago")
    expect(reason(crash("web", 1, 120))).toBeNull()
    expect(reason(crash("web", 9, 60 * 48))).toBeNull()
    expect(reason(crash("web", 0, 5))).toBeNull()
  })

  // #402
  it("says nothing about a worker that recycles itself every hour", () => {
    for (const health of [undefined, { state: "running", at: ago(2) }]) {
      const service = svc({ health, containerRuntime: [runtime({}), recycled] })
      expect(serviceStatusReason(service, nodes)).toBeNull()
      expect(hasFailingContainer(service)).toBe(false)
    }
  })

  // #402
  it("repeats the crash loop the health history reports", () => {
    const service = svc({
      health: {
        state: "restarting",
        detail: "worker keeps restarting, exit code 0",
        at: ago(1),
      },
      containerRuntime: [runtime({}), recycled],
    })
    expect(serviceStatusReason(service, nodes)).toBe(
      "worker keeps restarting, exit code 0"
    )
    expect(hasFailingContainer(service)).toBe(true)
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
  it("notices one failing container among healthy ones", () => {
    const among = (over: object, health?: object) =>
      hasFailingContainer(
        svc({ health, containerRuntime: [runtime({}), runtime(over)] })
      )
    expect(among({ state: "restarting" })).toBe(true)
    expect(among({ health: "unhealthy" })).toBe(true)
    // Up for a moment between two crashes, before the server has an opinion.
    const crash = { restartCount: 100, exitCode: 1, finishedAt: ago(1) }
    expect(among(crash)).toBe(true)
    expect(among({ ...crash, finishedAt: ago(30) })).toBe(false)
    expect(among({ ...crash, restartCount: 1 })).toBe(false)
    // #402: once it has one, the server decides.
    expect(among(crash, { state: "restarting", at: ago(1) })).toBe(true)
    expect(among(crash, { state: "running", at: ago(90) })).toBe(false)
  })

  it("leaves out services that are not meant to run or already count as failed", () => {
    const restarting = { containerState: "restarting" }
    expect(hasFailingContainer(svc(restarting))).toBe(true)
    for (const status of ["stopped", "failed", "deploying"]) {
      expect(hasFailingContainer(svc({ ...restarting, status }))).toBe(false)
    }
  })
})

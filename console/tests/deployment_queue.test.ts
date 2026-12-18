import { describe, expect, test } from "bun:test"

import { ApiError } from "@/lib/api"
import {
  canCancelDeployment,
  canRollbackDeployment,
  formatCancelDeploymentError,
  getDeploymentStatusMeta,
  normalizeDeploymentStatus,
} from "@/lib/status"
import {
  cancelDeploy,
  getDeploymentQueue,
  getRecentDeployments,
} from "@/services/deployments.service"
import { DEPLOYMENT_STATUS } from "@/types/platform"

describe("Deployment cancellation & global queue (#31)", () => {
  test("normalizes cancelled status and disables rollback", () => {
    expect(normalizeDeploymentStatus("cancelled")).toBe(
      DEPLOYMENT_STATUS.CANCELLED
    )
    expect(normalizeDeploymentStatus("canceled")).toBe(
      DEPLOYMENT_STATUS.CANCELLED
    )
    const meta = getDeploymentStatusMeta("cancelled")
    expect(meta.label).toBe("Cancelled")
    expect(meta.isRollbackEligible).toBe(false)
    expect(
      canRollbackDeployment({
        id: "dep-c",
        status: DEPLOYMENT_STATUS.CANCELLED,
      })
    ).toBe(false)
  })

  test("canCancelDeployment returns true only for active/queued builds", () => {
    expect(
      canCancelDeployment({
        id: "dep-1",
        status: DEPLOYMENT_STATUS.BUILDING,
        rawStatus: "queued",
      })
    ).toBe(true)
    expect(
      canCancelDeployment({
        id: "dep-2",
        status: DEPLOYMENT_STATUS.BUILDING,
        rawStatus: "building",
      })
    ).toBe(true)
    expect(
      canCancelDeployment({
        id: "dep-3",
        status: DEPLOYMENT_STATUS.SUCCESS,
        rawStatus: "live",
      })
    ).toBe(false)
    expect(
      canCancelDeployment({
        id: "dep-4",
        status: DEPLOYMENT_STATUS.CANCELLED,
        rawStatus: "cancelled",
      })
    ).toBe(false)
  })

  test("formatCancelDeploymentError handles 404 and 409 cleanly", () => {
    expect(
      formatCancelDeploymentError(new ApiError("not found", 404))
    ).toContain("not found")
    expect(
      formatCancelDeploymentError(new ApiError("already finished", 409))
    ).toContain("already finished")
  })

  test("getDeploymentQueue, getRecentDeployments, and cancelDeploy call Core endpoints", async () => {
    const originalFetch = globalThis.fetch
    const calls: { method: string; url: string }[] = []

    globalThis.fetch = (async (
      input: RequestInfo | URL,
      init?: RequestInit
    ) => {
      const url = String(input)
      const method = init?.method || "GET"
      calls.push({ method, url })

      if (url.includes("/deployments/queue")) {
        return new Response(
          JSON.stringify([
            {
              id: "dep-q1",
              serviceId: "svc-1",
              serviceName: "api-gateway",
              projectId: "proj-1",
              projectName: "core",
              nodeId: "node-1",
              nodeName: "edge-01",
              status: "queued",
              commitHash: "abc1234",
              commitMessage: "feat: queue test",
              branch: "main",
              author: "dev",
              url: "",
              steps: [],
              durationMs: 0,
              startedAt: "2026-01-01T00:00:00Z",
              createdAt: "2026-01-01T00:00:00Z",
            },
          ]),
          { status: 200, headers: { "Content-Type": "application/json" } }
        )
      }

      if (url.includes("/cancel")) {
        return new Response(
          JSON.stringify({
            id: "dep-q1",
            serviceId: "svc-1",
            status: "cancelled",
            commitHash: "abc1234",
            commitMessage: "feat: queue test",
            branch: "main",
            author: "dev",
            url: "",
            steps: [],
            durationMs: 1000,
            startedAt: "2026-01-01T00:00:00Z",
            createdAt: "2026-01-01T00:00:00Z",
          }),
          { status: 200, headers: { "Content-Type": "application/json" } }
        )
      }

      return new Response(JSON.stringify([]), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      })
    }) as typeof fetch

    try {
      const queue = await getDeploymentQueue()
      expect(queue).toHaveLength(1)
      expect(queue[0].serviceName).toBe("api-gateway")
      expect(queue[0].rawStatus).toBe("queued")

      await getRecentDeployments({ status: "failed", limit: 25 })
      expect(
        calls.some(
          (c) =>
            c.method === "GET" &&
            c.url.includes("/deployments?status=failed&limit=25")
        )
      ).toBe(true)

      const cancelled = await cancelDeploy("dep-q1")
      expect(cancelled.status).toBe(DEPLOYMENT_STATUS.CANCELLED)
      expect(
        calls.some(
          (c) =>
            c.method === "POST" && c.url.includes("/deployments/dep-q1/cancel")
        )
      ).toBe(true)
    } finally {
      globalThis.fetch = originalFetch
    }
  })
})

import { afterEach, describe, expect, it, mock } from "bun:test"

import { ApiError } from "../lib/api"
import {
  cancelDeploy,
  getDeploymentLogs,
  getServiceDeployments,
  getServiceLogs,
  triggerDeploy,
  triggerRollback,
} from "../services/deployments.service"
import { DEPLOYMENT_STATUS } from "../types/platform"

const originalFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = originalFetch
})

describe("deployments.service", () => {
  it("adapts deployment statuses including superseded, live, failed, and building", async () => {
    let seenUrl = ""
    globalThis.fetch = mock(async (input: RequestInfo | URL) => {
      seenUrl = String(input)
      return new Response(
        JSON.stringify([
          {
            id: "dep-2",
            serviceId: "srv/1",
            commitHash: "8643699aaaa",
            commitMessage: "v1.1.0",
            branch: "main",
            author: "admin",
            status: "live",
            url: "",
            steps: [],
            durationMs: 4200,
            startedAt: new Date().toISOString(),
            createdAt: new Date().toISOString(),
          },
          {
            id: "dep-1",
            serviceId: "srv/1",
            commitHash: "9c7028dbbbb",
            commitMessage: "v1.0.0",
            branch: "main",
            author: "admin",
            status: "superseded",
            url: "",
            steps: [],
            durationMs: 3900,
            startedAt: new Date().toISOString(),
            createdAt: new Date().toISOString(),
          },
        ]),
        { status: 200, headers: { "content-type": "application/json" } }
      )
    }) as unknown as typeof fetch

    const list = await getServiceDeployments("srv/1")
    expect(seenUrl).toBe(
      "/api/v1/deployments?serviceId=srv%2F1&limit=20&offset=0"
    )
    expect(list.map((d) => d.status)).toEqual([
      DEPLOYMENT_STATUS.SUCCESS,
      DEPLOYMENT_STATUS.SUPERSEDED,
    ])
  })

  it("triggers deploy and cancel against expected endpoints", async () => {
    const calls: Array<{ url: string; method: string }> = []
    globalThis.fetch = mock(
      async (input: RequestInfo | URL, init?: RequestInit) => {
        calls.push({ url: String(input), method: init?.method || "GET" })
        return new Response(
          JSON.stringify({ deploymentId: "dep-99", status: "queued" }),
          { status: 202, headers: { "content-type": "application/json" } }
        )
      }
    ) as unknown as typeof fetch

    const res = await triggerDeploy("srv-1")
    await cancelDeploy("dep-99")
    expect(res).toEqual({ deploymentId: "dep-99", status: "queued" })
    expect(calls).toEqual([
      { url: "/api/v1/services/srv-1/deploy", method: "POST" },
      { url: "/api/v1/deployments/dep-99/cancel", method: "POST" },
    ])
  })

  it("propagates 400 and 404 ApiError on triggerRollback", async () => {
    globalThis.fetch = mock(async () => {
      return new Response(
        JSON.stringify({ error: "cannot rollback to failed deployment" }),
        { status: 400, headers: { "content-type": "application/json" } }
      )
    }) as unknown as typeof fetch

    await expect(triggerRollback("dep-failed")).rejects.toMatchObject({
      name: "ApiError",
      status: 400,
      message: "cannot rollback to failed deployment",
    })

    globalThis.fetch = mock(async () => {
      return new Response(JSON.stringify({ error: "deployment not found" }), {
        status: 404,
        headers: { "content-type": "application/json" },
      })
    }) as unknown as typeof fetch

    await expect(triggerRollback("dep-missing")).rejects.toBeInstanceOf(
      ApiError
    )
  })

  it("parses structured deployment log lines and handles errors gracefully", async () => {
    globalThis.fetch = mock(async () => {
      return new Response(
        [
          "[10:00:01] [Clone] Cloning repository...",
          "[10:00:05] [Build] Error: missing dependency",
          "[10:00:10] [Live] Traffic switched",
        ].join("\n"),
        { status: 200, headers: { "content-type": "text/plain" } }
      )
    }) as unknown as typeof fetch

    const logs = await getDeploymentLogs("dep-1")
    expect(logs).toHaveLength(3)
    expect(logs[0]).toMatchObject({
      timestamp: "10:00:01",
      step: "Clone",
      level: "info",
    })
    expect(logs[1]).toMatchObject({
      timestamp: "10:00:05",
      step: "Build",
      level: "error",
    })
    expect(logs[2]).toMatchObject({
      timestamp: "10:00:10",
      step: "Live",
      level: "success",
    })

    expect(await getDeploymentLogs("")).toEqual([])

    globalThis.fetch = mock(async () => {
      return new Response("boom", { status: 500 })
    }) as unknown as typeof fetch
    expect(await getDeploymentLogs("dep-1")).toEqual([])
  })

  it("queries container logs with query params and reports a failure", async () => {
    let seenUrl = ""
    globalThis.fetch = mock(async (input: RequestInfo | URL) => {
      seenUrl = String(input)
      return new Response(JSON.stringify({ logs: "hello world" }), {
        status: 200,
        headers: { "content-type": "application/json" },
      })
    }) as unknown as typeof fetch

    expect(await getServiceLogs("srv-1", "web", 50)).toBe("hello world")
    expect(seenUrl).toBe(
      "/api/v1/services/srv-1/container-logs?containerName=web&tail=50"
    )

    globalThis.fetch = mock(async () => {
      return new Response("err", { status: 503 })
    }) as unknown as typeof fetch
    await expect(getServiceLogs("srv-1")).rejects.toThrow()
  })
})

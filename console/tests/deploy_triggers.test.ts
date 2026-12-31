import { describe, expect, test } from "bun:test"

import { adaptService, adaptTrigger } from "@/lib/adapters"
import {
  canRollbackDeployment,
  DEPLOYMENT_STATUS_FILTER_OPTIONS,
  getDeploymentStatusMeta,
  normalizeDeploymentStatus,
} from "@/lib/status"
import {
  formatWatchPathsInput,
  parseWatchPathsInput,
  updateService,
} from "@/services/services.service"
import { DEPLOYMENT_STATUS } from "@/types/platform"

describe("Monorepo watch paths & tag triggers (#30)", () => {
  test("parseWatchPathsInput splits commas/newlines and trims empties", () => {
    expect(
      parseWatchPathsInput("apps/web/**, packages/ui/**\n , docs/* ")
    ).toEqual(["apps/web/**", "packages/ui/**", "docs/*"])
    expect(parseWatchPathsInput("   ")).toEqual([])
  })

  test("formatWatchPathsInput joins watch paths cleanly", () => {
    expect(formatWatchPathsInput(["apps/api/**", "libs/core/**"])).toBe(
      "apps/api/**, libs/core/**"
    )
    expect(formatWatchPathsInput([])).toBe("")
    expect(formatWatchPathsInput(undefined)).toBe("")
  })

  test("adaptService maps watchPaths, triggerType, and tagPattern", () => {
    const adapted = adaptService({
      id: "svc-mono",
      projectId: "proj-1",
      nodeId: "node-1",
      name: "web-app",
      slug: "web-app",
      type: "dockerfile",
      status: "running",
      repository: "https://github.com/acme/mono.git",
      branch: "main",
      watchPaths: ["apps/web/**", "packages/ui/**"],
      triggerType: "tag",
      tagPattern: "v*",
      ports: [3000],
      domains: [],
      publishToHost: false,
      autoRollbackEnabled: true,
      replicas: 1,
      limits: { cpuCores: 1, memoryMb: 512, swapMb: 0 },
      maintenanceMode: false,
      createdAt: "2026-01-01T00:00:00Z",
      updatedAt: "2026-01-01T00:00:00Z",
    })

    expect(adapted.watchPaths).toEqual(["apps/web/**", "packages/ui/**"])
    expect(adapted.triggerType).toBe("tag")
    expect(adapted.tagPattern).toBe("v*")
  })

  test("a trigger that deploys only by hand is not read as push", () => {
    expect(adaptTrigger("none")).toBe("none")
    expect(adaptTrigger("tag")).toBe("tag")
    expect(adaptTrigger(undefined)).toBe("push")
  })

  test("normalizeDeploymentStatus and getDeploymentStatusMeta handle skipped cleanly", () => {
    expect(normalizeDeploymentStatus("skipped")).toBe(DEPLOYMENT_STATUS.SKIPPED)
    const meta = getDeploymentStatusMeta("skipped")
    expect(meta.label).toBe("Skipped")
    expect(meta.tone).toBe("neutral")
    expect(meta.isRollbackEligible).toBe(false)
    expect(
      canRollbackDeployment({
        id: "dep-skip",
        status: DEPLOYMENT_STATUS.SKIPPED,
      })
    ).toBe(false)
    expect(
      DEPLOYMENT_STATUS_FILTER_OPTIONS.some(
        (opt) => opt.value === DEPLOYMENT_STATUS.SKIPPED
      )
    ).toBe(true)
  })

  test("updateService sends watchPaths, triggerType, and tagPattern via PATCH", async () => {
    const originalFetch = globalThis.fetch
    let capturedMethod = ""
    let capturedUrl = ""
    let capturedBody: Record<string, unknown> = {}

    globalThis.fetch = (async (
      input: RequestInfo | URL,
      init?: RequestInit
    ) => {
      capturedUrl = String(input)
      capturedMethod = init?.method || "GET"
      capturedBody = JSON.parse(String(init?.body || "{}"))
      return new Response(
        JSON.stringify({
          id: "svc-1",
          projectId: "proj-1",
          nodeId: "node-1",
          name: "api",
          slug: "api",
          type: "dockerfile",
          status: "running",
          ports: [8080],
          domains: [],
          publishToHost: false,
          autoRollbackEnabled: false,
          replicas: 1,
          limits: { cpuCores: 1, memoryMb: 512, swapMb: 0 },
          maintenanceMode: false,
          watchPaths: ["services/api/**"],
          triggerType: "push",
          tagPattern: "",
          createdAt: "2026-01-01T00:00:00Z",
          updatedAt: "2026-01-01T00:00:00Z",
        }),
        { status: 200, headers: { "Content-Type": "application/json" } }
      )
    }) as typeof fetch

    try {
      const updated = await updateService("svc-1", {
        triggerType: "push",
        watchPaths: ["services/api/**"],
        tagPattern: "",
      })
      expect(capturedMethod).toBe("PATCH")
      expect(capturedUrl).toContain("/services/svc-1")
      expect(capturedBody.triggerType).toBe("push")
      expect(capturedBody.watchPaths).toEqual(["services/api/**"])
      expect(capturedBody.tagPattern).toBe("")
      expect(updated.watchPaths).toEqual(["services/api/**"])
    } finally {
      globalThis.fetch = originalFetch
    }
  })
})

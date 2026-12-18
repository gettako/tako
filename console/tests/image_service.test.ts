import { afterEach, describe, expect, it, mock } from "bun:test"

import { adaptService } from "../lib/adapters"
import { createService } from "../services/services.service"
import { SERVICE_TYPE } from "../types/platform"

const originalFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = originalFetch
})

describe("pre-built Docker image service mode (#5)", () => {
  it("sends image reference without requiring repository or dockerfile", async () => {
    let capturedBody: Record<string, unknown> = {}
    globalThis.fetch = mock(
      async (_input: RequestInfo | URL, init?: RequestInit) => {
        capturedBody = JSON.parse(String(init?.body || "{}")) as Record<
          string,
          unknown
        >
        return new Response(
          JSON.stringify({
            id: "srv-img-1",
            projectId: "proj-1",
            nodeId: "node-1",
            name: "vaultwarden",
            slug: "vaultwarden",
            type: "image",
            status: "stopped",
            repository: "",
            branch: "",
            dockerfile: "",
            image: "vaultwarden/server:latest",
            ports: [80],
            domains: ["vault.example.com"],
            publishToHost: false,
            autoRollbackEnabled: true,
            replicas: 1,
            limits: { cpuCores: 1, memoryMb: 512, swapMb: 512 },
            maintenanceMode: false,
            createdAt: new Date().toISOString(),
            updatedAt: new Date().toISOString(),
          }),
          { status: 201, headers: { "content-type": "application/json" } }
        )
      }
    ) as unknown as typeof fetch

    const created = await createService({
      projectId: "proj-1",
      nodeId: "node-1",
      name: "vaultwarden",
      slug: "vaultwarden",
      type: SERVICE_TYPE.IMAGE,
      repository: "",
      branch: "",
      dockerfile: "",
      image: "vaultwarden/server:latest",
      composeFile: "",
      ports: [80],
      domains: ["vault.example.com"],
      environmentVars: { SIGNUPS_ALLOWED: "false" },
      publishToHost: false,
      limits: { cpuCores: 1, memoryMb: 512 },
      replicas: 1,
    })

    expect(capturedBody.type).toBe("image")
    expect(capturedBody.image).toBe("vaultwarden/server:latest")
    expect(capturedBody.repository).toBe("")
    expect(capturedBody.dockerfile).toBe("")
    expect(capturedBody.domains).toEqual(["vault.example.com"])
    expect(capturedBody.publishToHost).toBe(false)
    expect(created.type).toBe(SERVICE_TYPE.IMAGE)
    expect(created.image).toBe("vaultwarden/server:latest")
  })

  it("adapts API image services cleanly", () => {
    const adapted = adaptService({
      id: "srv-img-2",
      projectId: "proj-1",
      nodeId: "node-1",
      name: "nginx",
      slug: "nginx",
      type: "image",
      status: "running",
      image: "nginx:alpine",
      ports: [80],
      domains: [],
      publishToHost: false,
      autoRollbackEnabled: true,
      replicas: 1,
      limits: { cpuCores: 0.5, memoryMb: 256, swapMb: 0 },
      maintenanceMode: false,
      createdAt: new Date().toISOString(),
      updatedAt: new Date().toISOString(),
    })

    expect(adapted.type).toBe(SERVICE_TYPE.IMAGE)
    expect(adapted.image).toBe("nginx:alpine")
  })
})

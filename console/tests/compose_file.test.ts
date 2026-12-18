import { afterEach, describe, expect, it, mock } from "bun:test"

import { adaptService } from "../lib/adapters"
import { createService, updateService } from "../services/services.service"
import { SERVICE_TYPE } from "../types/platform"

const originalFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = originalFetch
})

const VALID_COMPOSE = `services:
  web:
    image: nginx:alpine
    ports:
      - "8080:80"
`

describe("composeFile persistence and adaptation (#4)", () => {
  it("sends composeFile on createService and updateService and maps ServiceResponse.composeFile", async () => {
    const captured: Array<{ method: string; body: Record<string, unknown> }> =
      []

    globalThis.fetch = mock(
      async (_input: RequestInfo | URL, init?: RequestInit) => {
        const parsed = JSON.parse(String(init?.body || "{}")) as Record<
          string,
          unknown
        >
        captured.push({ method: init?.method || "GET", body: parsed })
        return new Response(
          JSON.stringify({
            id: "srv-compose-1",
            projectId: "proj-1",
            nodeId: "node-1",
            name: "stack-app",
            slug: "stack-app",
            type: "docker-compose",
            status: "stopped",
            composeFile: parsed.composeFile || "",
            ports: [8080],
            domains: [],
            publishToHost: false,
            autoRollbackEnabled: true,
            replicas: 1,
            limits: { cpuCores: 1, memoryMb: 512, swapMb: 0 },
            maintenanceMode: false,
            createdAt: new Date().toISOString(),
            updatedAt: new Date().toISOString(),
          }),
          { status: 200, headers: { "content-type": "application/json" } }
        )
      }
    ) as unknown as typeof fetch

    const created = await createService({
      projectId: "proj-1",
      nodeId: "node-1",
      name: "stack-app",
      slug: "stack-app",
      type: SERVICE_TYPE.COMPOSE,
      repository: "",
      branch: "main",
      dockerfile: "",
      image: "",
      composeFile: VALID_COMPOSE,
      ports: [8080],
      domains: [],
      environmentVars: {},
      publishToHost: false,
      limits: { cpuCores: 1, memoryMb: 512 },
      replicas: 1,
    })

    expect(captured[0].method).toBe("POST")
    expect(captured[0].body.composeFile).toBe(VALID_COMPOSE)
    expect(created.type).toBe(SERVICE_TYPE.COMPOSE)
    expect(created.composeContent).toBe(VALID_COMPOSE)

    const updatedYaml = `${VALID_COMPOSE}  worker:\n    image: alpine:latest\n`
    const updated = await updateService("srv-compose-1", {
      composeContent: updatedYaml,
    })

    expect(captured[1].method).toBe("PATCH")
    expect(captured[1].body.composeFile).toBe(updatedYaml)
    expect(captured[1].body.composeContent).toBeUndefined()
    expect(updated.composeContent).toBe(updatedYaml)
  })

  it("adapts ServiceResponse.composeFile into composeContent cleanly", () => {
    const adapted = adaptService({
      id: "srv-compose-2",
      projectId: "proj-1",
      nodeId: "node-1",
      name: "demo-compose",
      slug: "demo-compose",
      type: "docker-compose",
      status: "running",
      composeFile: VALID_COMPOSE,
      ports: [8080],
      domains: [],
      publishToHost: false,
      autoRollbackEnabled: true,
      replicas: 1,
      limits: { cpuCores: 1, memoryMb: 512, swapMb: 0 },
      maintenanceMode: false,
      createdAt: new Date().toISOString(),
      updatedAt: new Date().toISOString(),
    })

    expect(adapted.type).toBe(SERVICE_TYPE.COMPOSE)
    expect(adapted.composeContent).toBe(VALID_COMPOSE)
  })
})

describe("compose domain targets (#41)", () => {
  it("exposes compose services as domain targets and keeps each domain's target service", () => {
    const service = adaptService({
      id: "srv-1",
      projectId: "proj-1",
      nodeId: "node-1",
      name: "Stack",
      slug: "stack",
      type: "compose",
      status: "healthy",
      composeFile: VALID_COMPOSE,
      composeServices: [
        { name: "app", ports: [3000] },
        { name: "worker", ports: [] },
      ],
      domainDetails: [
        {
          id: "dom-1",
          domain: "spmb.example.com",
          ssl: true,
          primary: true,
          port: 4000,
          path: "/",
          targetService: "worker",
          createdAt: "2026-12-18T00:00:00Z",
        },
      ],
    } as unknown as Parameters<typeof adaptService>[0])

    expect(service.containers?.map((c) => c.name)).toEqual(["app", "worker"])
    expect(service.containers?.[0].ports).toEqual([
      { port: 3000, protocol: "tcp" },
    ])
    expect(service.domains?.[0].targetService).toBe("worker")
    expect(service.domains?.[0].targetContainer).toBe("worker")
    expect(service.domains?.[0].targetPort).toBe(4000)
  })
})

import { afterEach, describe, expect, it, mock } from "bun:test"

import { adaptService } from "../lib/adapters"
import { normalizeServiceVolumes, validateServiceVolume } from "../lib/volumes"
import { createService, updateService } from "../services/services.service"

const originalFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = originalFetch
})

describe("persistent volume & bind mount validation (#2)", () => {
  it("accepts valid named volumes and absolute bind mounts", () => {
    expect(
      validateServiceVolume({
        type: "volume",
        source: "vaultwarden_data",
        target: "/data",
        readOnly: false,
      })
    ).toBeNull()

    expect(
      validateServiceVolume({
        type: "bind",
        source: "/etc/timezone",
        target: "/etc/timezone",
        readOnly: true,
      })
    ).toBeNull()
  })

  it("rejects invalid volume names, relative bind sources, and non-absolute or traversal targets", () => {
    expect(
      validateServiceVolume({ type: "volume", source: "", target: "/data" })
    ).toContain("Volume name is required")

    expect(
      validateServiceVolume({
        type: "volume",
        source: "-invalid/name",
        target: "/data",
      })
    ).toContain("Volume name")

    expect(
      validateServiceVolume({
        type: "bind",
        source: "relative/path",
        target: "/data",
      })
    ).toContain("absolute path")

    expect(
      validateServiceVolume({
        type: "volume",
        source: "app_data",
        target: "data",
      })
    ).toContain("start with /")

    expect(
      validateServiceVolume({
        type: "bind",
        source: "/host/data",
        target: "/data/../etc",
      })
    ).toContain("..")
  })

  it("normalizes and adapts API service volumes", () => {
    const normalized = normalizeServiceVolumes([
      { type: "volume", source: " vw_data ", target: " /data " },
      { type: "bind", source: "/srv/cfg", target: "/cfg", readOnly: true },
    ])
    expect(normalized).toEqual([
      { type: "volume", source: "vw_data", target: "/data", readOnly: false },
      { type: "bind", source: "/srv/cfg", target: "/cfg", readOnly: true },
    ])

    const adapted = adaptService({
      id: "srv-vol",
      projectId: "proj-1",
      nodeId: "node-1",
      name: "vault",
      slug: "vault",
      type: "image",
      status: "running",
      image: "vaultwarden/server:latest",
      ports: [80],
      domains: [],
      publishToHost: false,
      autoRollbackEnabled: true,
      replicas: 1,
      limits: { cpuCores: 1, memoryMb: 512, swapMb: 0 },
      volumes: [
        { type: "volume", source: "vw_data", target: "/data", readOnly: false },
        {
          type: "bind",
          source: "/etc/localtime",
          target: "/etc/localtime",
          readOnly: true,
        },
      ],
      maintenanceMode: false,
      createdAt: new Date().toISOString(),
      updatedAt: new Date().toISOString(),
    })

    expect(adapted.volumes).toEqual([
      { type: "volume", source: "vw_data", target: "/data", readOnly: false },
      {
        type: "bind",
        source: "/etc/localtime",
        target: "/etc/localtime",
        readOnly: true,
      },
    ])
  })

  it("sends volumes in createService POST and updateService PATCH payloads", async () => {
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
            id: "srv-vol",
            projectId: "proj-1",
            nodeId: "node-1",
            name: "vault",
            slug: "vault",
            type: "image",
            status: "stopped",
            image: "vaultwarden/server:latest",
            ports: [80],
            domains: [],
            publishToHost: false,
            autoRollbackEnabled: true,
            replicas: 1,
            limits: { cpuCores: 1, memoryMb: 512, swapMb: 0 },
            volumes: parsed.volumes || [],
            maintenanceMode: false,
            createdAt: new Date().toISOString(),
            updatedAt: new Date().toISOString(),
          }),
          { status: 200, headers: { "content-type": "application/json" } }
        )
      }
    ) as unknown as typeof fetch

    await createService({
      projectId: "proj-1",
      nodeId: "node-1",
      name: "vault",
      slug: "vault",
      type: "image",
      repository: "",
      branch: "",
      dockerfile: "",
      image: "vaultwarden/server:latest",
      composeFile: "",
      ports: [80],
      domains: [],
      environmentVars: {},
      volumes: [
        { type: "volume", source: "vw_data", target: "/data", readOnly: false },
      ],
      publishToHost: false,
      limits: { cpuCores: 1, memoryMb: 512 },
      replicas: 1,
    })

    await updateService("srv-vol", {
      volumes: [
        { type: "volume", source: "vw_data", target: "/data", readOnly: false },
        {
          type: "bind",
          source: "/opt/config",
          target: "/config",
          readOnly: true,
        },
      ],
    })

    expect(captured[0].method).toBe("POST")
    expect(captured[0].body.volumes).toEqual([
      { type: "volume", source: "vw_data", target: "/data", readOnly: false },
    ])
    expect(captured[1].method).toBe("PATCH")
    expect(captured[1].body.volumes).toEqual([
      { type: "volume", source: "vw_data", target: "/data", readOnly: false },
      {
        type: "bind",
        source: "/opt/config",
        target: "/config",
        readOnly: true,
      },
    ])
  })
})

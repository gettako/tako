import { afterEach, describe, expect, it, mock } from "bun:test"

import { adaptService } from "../lib/adapters"
import {
  fromApiPortMappings,
  toApiPortMappings,
  validatePortMapping,
} from "../lib/ports"
import { createService, updateService } from "../services/services.service"

const originalFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = originalFetch
})

describe("multi-port TCP/UDP portMappings (#3)", () => {
  it("validates port ranges, protocols, hostIp, and duplicate hostIp:hostPort/protocol", () => {
    expect(
      validatePortMapping({ host: 53, container: 53, protocol: "udp" })
    ).toBeNull()
    expect(
      validatePortMapping({ host: 53, container: 53, protocol: "tcp" }, [
        { host: 53, container: 53, protocol: "udp" },
      ])
    ).toBeNull()

    expect(
      validatePortMapping({ host: 53, container: 53, protocol: "udp" }, [
        { host: 53, container: 53, protocol: "udp" },
      ])
    ).toContain("Duplicate")

    expect(
      validatePortMapping({ host: 0, container: 53, protocol: "tcp" })
    ).toContain("1 and 65535")

    expect(
      validatePortMapping({
        host: 853,
        container: 853,
        protocol: "tcp",
        hostIp: "not-an-ip",
      })
    ).toContain("Host IP")
  })

  it("preserves API portMappings including UDP and hostIp in adaptService", () => {
    const adapted = adaptService({
      id: "srv-adguard",
      projectId: "proj-1",
      nodeId: "node-1",
      name: "adguard",
      slug: "adguard",
      type: "image",
      status: "running",
      image: "adguard/adguardhome:latest",
      ports: [3000],
      portMappings: [
        { hostPort: 53, containerPort: 53, protocol: "udp", hostIp: "0.0.0.0" },
        { hostPort: 53, containerPort: 53, protocol: "tcp", hostIp: "0.0.0.0" },
        {
          hostPort: 853,
          containerPort: 853,
          protocol: "tcp",
          hostIp: "127.0.0.1",
        },
      ],
      domains: ["dns.example.com"],
      publishToHost: false,
      autoRollbackEnabled: true,
      replicas: 1,
      limits: { cpuCores: 1, memoryMb: 512, swapMb: 0 },
      maintenanceMode: false,
      createdAt: new Date().toISOString(),
      updatedAt: new Date().toISOString(),
    })

    expect(adapted.portMappings).toEqual([
      { host: 53, container: 53, protocol: "udp", hostIp: "0.0.0.0" },
      { host: 53, container: 53, protocol: "tcp", hostIp: "0.0.0.0" },
      { host: 853, container: 853, protocol: "tcp", hostIp: "127.0.0.1" },
    ])

    // Fallback to legacy ports array when portMappings is empty
    expect(fromApiPortMappings({ ports: [8080], publishToHost: true })).toEqual(
      [{ host: 8080, container: 8080, protocol: "tcp" }]
    )
  })

  it("converts UI portMappings to Core API contract on createService and updateService", async () => {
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
            id: "srv-adguard",
            projectId: "proj-1",
            nodeId: "node-1",
            name: "adguard",
            slug: "adguard",
            type: "image",
            status: "stopped",
            image: "adguard/adguardhome:latest",
            ports: [3000],
            portMappings: parsed.portMappings || [],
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

    const mappings = [
      { host: 53, container: 53, protocol: "udp" as const },
      { host: 53, container: 53, protocol: "tcp" as const },
      {
        host: 853,
        container: 853,
        protocol: "tcp" as const,
        hostIp: "127.0.0.1",
      },
    ]

    expect(toApiPortMappings(mappings)).toEqual([
      { hostPort: 53, containerPort: 53, protocol: "udp" },
      { hostPort: 53, containerPort: 53, protocol: "tcp" },
      {
        hostPort: 853,
        containerPort: 853,
        protocol: "tcp",
        hostIp: "127.0.0.1",
      },
    ])

    await createService({
      projectId: "proj-1",
      nodeId: "node-1",
      name: "adguard",
      slug: "adguard",
      type: "image",
      repository: "",
      branch: "",
      dockerfile: "",
      image: "adguard/adguardhome:latest",
      composeFile: "",
      ports: [3000],
      portMappings: mappings,
      domains: [],
      environmentVars: {},
      publishToHost: false,
      limits: { cpuCores: 1, memoryMb: 512 },
      replicas: 1,
    })

    await updateService("srv-adguard", { portMappings: mappings })

    expect(captured[0].body.ports).toEqual([3000])
    expect(captured[0].body.portMappings).toEqual([
      { hostPort: 53, containerPort: 53, protocol: "udp" },
      { hostPort: 53, containerPort: 53, protocol: "tcp" },
      {
        hostPort: 853,
        containerPort: 853,
        protocol: "tcp",
        hostIp: "127.0.0.1",
      },
    ])
    expect(captured[1].body.portMappings).toEqual(captured[0].body.portMappings)
  })
})

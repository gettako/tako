import { describe, expect, test } from "bun:test"

import { adaptService } from "@/lib/adapters"
import { resolveClusterDnsTargetIp } from "@/lib/domain"
import { formatPortMappingDisplay } from "@/lib/ports"
import { resolveTimezoneOption } from "@/components/profile/profile-general-tab"
import { NODE_ROLE, NODE_STATUS, SERVICE_TYPE } from "@/types/platform"

describe("Issue #29 Wave B fixes", () => {
  test("formatPortMappingDisplay hides 0: host port prefix when unpublished", () => {
    expect(
      formatPortMappingDisplay({ host: 0, container: 8080, protocol: "tcp" })
    ).toBe("8080/tcp")
    expect(
      formatPortMappingDisplay({ host: 0, container: 53, protocol: "udp" })
    ).toBe("53/udp")
    expect(
      formatPortMappingDisplay({ host: 8080, container: 80, protocol: "tcp" })
    ).toBe("8080:80")
    expect(
      formatPortMappingDisplay({ host: 5300, container: 53, protocol: "udp" })
    ).toBe("5300:53/udp")
  })

  test("resolveClusterDnsTargetIp prioritizes online leader public IP and ignores loopback", () => {
    const ip = resolveClusterDnsTargetIp([
      {
        role: NODE_ROLE.WORKER,
        status: NODE_STATUS.ONLINE,
        publicIp: "203.0.113.20",
        ipAddress: "10.0.0.20",
      },
      {
        role: NODE_ROLE.MASTER,
        status: NODE_STATUS.ONLINE,
        publicIp: "203.0.113.10",
        ipAddress: "10.0.0.10",
      },
    ])
    expect(ip).toBe("203.0.113.10")

    const fallbackOnlinePublic = resolveClusterDnsTargetIp([
      {
        role: NODE_ROLE.MASTER,
        status: NODE_STATUS.OFFLINE,
        publicIp: "198.51.100.1",
        ipAddress: "127.0.0.1",
      },
      {
        role: NODE_ROLE.WORKER,
        status: NODE_STATUS.ONLINE,
        publicIp: "203.0.113.25",
        ipAddress: "10.0.0.25",
      },
    ])
    expect(fallbackOnlinePublic).toBe("203.0.113.25")

    const loopbackOnly = resolveClusterDnsTargetIp([
      {
        role: NODE_ROLE.MASTER,
        status: NODE_STATUS.ONLINE,
        publicIp: "",
        ipAddress: "127.0.0.1",
      },
    ])
    expect(loopbackOnly).toBe("")
  })

  test("resolveTimezoneOption matches short timezone IDs like UTC to dropdown values", () => {
    expect(resolveTimezoneOption("UTC")).toBe(
      "UTC (Coordinated Universal Time)"
    )
    expect(resolveTimezoneOption("Asia/Singapore")).toBe(
      "Asia/Singapore (UTC+08:00)"
    )
    expect(resolveTimezoneOption("")).toBe("UTC (Coordinated Universal Time)")
  })

  test("adaptService maps image-only docker services to SERVICE_TYPE.IMAGE", () => {
    const adapted = adaptService({
      id: "svc-img",
      projectId: "proj-1",
      nodeId: "node-1",
      name: "nginx-edge",
      slug: "nginx-edge",
      type: "docker",
      image: "nginx:alpine",
      repository: "",
      branch: "",
      status: "running",
      ports: [80],
      domains: [],
      replicas: 1,
      publishToHost: false,
      autoRollbackEnabled: false,
      limits: { cpuCores: 1, memoryMb: 512, swapMb: 0 },
      maintenanceMode: false,
      createdAt: "2026-01-01T00:00:00Z",
      updatedAt: "2026-01-01T00:00:00Z",
    })
    expect(adapted.type).toBe(SERVICE_TYPE.IMAGE)
  })
})

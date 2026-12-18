import { describe, expect, test } from "bun:test"

import {
  adaptService,
  applyContainerTelemetryToServices,
  sumTotalMemoryGb,
} from "@/lib/adapters"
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

  test("adaptService maps legacy app/dockerfile/empty image services to IMAGE and composeFile to COMPOSE", () => {
    const base = {
      id: "svc-legacy",
      projectId: "proj-1",
      nodeId: "node-1",
      name: "Hello Tako",
      slug: "hello-tako",
      status: "running",
      image: "nginx:alpine",
      repository: "",
      branch: "",
      ports: [80],
      domains: [],
      replicas: 1,
      publishToHost: false,
      autoRollbackEnabled: false,
      limits: { cpuCores: 1, memoryMb: 512, swapMb: 0 },
      maintenanceMode: false,
      createdAt: "2026-01-01T00:00:00Z",
      updatedAt: "2026-01-01T00:00:00Z",
    }

    expect(adaptService({ ...base, type: "app" }).type).toBe(SERVICE_TYPE.IMAGE)
    expect(adaptService({ ...base, type: "dockerfile" }).type).toBe(
      SERVICE_TYPE.IMAGE
    )
    expect(adaptService({ ...base, type: "" }).type).toBe(SERVICE_TYPE.IMAGE)
    expect(
      adaptService({
        ...base,
        type: "app",
        composeFile: "services:\n  web:\n    image: nginx:alpine\n",
      }).type
    ).toBe(SERVICE_TYPE.COMPOSE)
  })

  test("applyContainerTelemetryToServices updates RAM/CPU via service_id, service_slug, and container name", () => {
    const makeSvc = (id: string, slug: string) =>
      adaptService({
        id,
        projectId: "proj-1",
        nodeId: "node-1",
        name: slug,
        slug,
        type: "image",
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

    const services = [
      makeSvc("svc-by-id", "alpha"),
      makeSvc("svc-by-slug", "beta"),
      makeSvc("svc-by-name", "gamma"),
    ]

    const updated = applyContainerTelemetryToServices(services, [
      {
        service_id: "SVC-BY-ID",
        cpu_percent: 1.24,
        memory_used_mb: 4,
        memory_limit_mb: 0,
        network_rx_kbps: 2048,
        network_tx_kbps: 1024,
      },
      {
        service_slug: "BETA",
        cpu_percent: 3.56,
        memory_used_mb: 12,
        memory_limit_mb: 256,
      },
      {
        name: "/tako-app-gamma-9f2a1b",
        cpu_percent: 0.44,
        memory_used_mb: 8,
        memory_limit_mb: 0,
      },
    ])

    expect(updated[0].metrics.memoryMb).toBe(4)
    expect(updated[0].metrics.cpuPercent).toBe(1.2)
    expect(updated[0].metrics.memoryLimitMb).toBe(512)
    expect(updated[0].metrics.networkRxMb).toBe(2)
    expect(updated[0].metrics.networkTxMb).toBe(1)

    expect(updated[1].metrics.memoryMb).toBe(12)
    expect(updated[1].metrics.cpuPercent).toBe(3.6)
    expect(updated[1].metrics.memoryLimitMb).toBe(256)

    expect(updated[2].metrics.memoryMb).toBe(8)
    expect(updated[2].metrics.cpuPercent).toBe(0.4)
    expect(updated[2].metrics.memoryLimitMb).toBe(512)
  })
})

describe("Fleet memory total formatting (#43)", () => {
  test("sumTotalMemoryGb rounds float sums to one decimal", () => {
    // 23.4 + 7.4 style per-node values accumulate float noise.
    expect(
      sumTotalMemoryGb([
        { totalMemoryGb: 23.4 },
        { totalMemoryGb: 7.4 },
      ])
    ).toBe(30.8)
    expect(
      sumTotalMemoryGb([
        { totalMemoryGb: 0.1 },
        { totalMemoryGb: 0.2 },
        { totalMemoryGb: 30.5 },
      ])
    ).toBe(30.8)
    expect(sumTotalMemoryGb([])).toBe(0)
  })
})

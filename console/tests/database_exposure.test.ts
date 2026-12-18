import { describe, expect, it } from "bun:test"

import {
  adaptService,
  formatHostExposureLabel,
  isMaskedConnectionString,
} from "../lib/adapters"

describe("database exposure & connectionString masking (#25)", () => {
  it("detects masked connection strings from list responses", () => {
    expect(
      isMaskedConnectionString("postgres://tako:********@127.0.0.1:5432/app")
    ).toBe(true)
    expect(isMaskedConnectionString("redis://:********@127.0.0.1:6379")).toBe(
      true
    )
    expect(
      isMaskedConnectionString("postgres://tako:realpass@127.0.0.1:5432/app")
    ).toBe(false)
    expect(isMaskedConnectionString("")).toBe(false)
    expect(isMaskedConnectionString(undefined)).toBe(false)
  })

  it("formats host port exposure labels accurately", () => {
    expect(formatHostExposureLabel(false)).toBe("Private / Localhost")
    expect(formatHostExposureLabel(true)).toBe("Public 0.0.0.0")
  })

  it("preserves databaseType, databaseVersion, connectionString, and publishToHost in adaptService", () => {
    const adapted = adaptService({
      id: "srv-db-1",
      projectId: "proj-1",
      nodeId: "node-1",
      name: "primary-postgres",
      slug: "primary-postgres",
      type: "database",
      status: "running",
      databaseType: "postgres",
      databaseVersion: "16",
      connectionString: "postgres://tako:********@127.0.0.1:5432/app",
      ports: [5432],
      domains: [],
      publishToHost: false,
      autoRollbackEnabled: true,
      replicas: 1,
      limits: { cpuCores: 1, memoryMb: 1024, swapMb: 0 },
      maintenanceMode: false,
      createdAt: new Date().toISOString(),
      updatedAt: new Date().toISOString(),
    })

    expect(adapted.publishToHost).toBe(false)
    expect(adapted.databaseType).toBe("postgres")
    expect(adapted.databaseVersion).toBe("16")
    expect(adapted.connectionString).toBe(
      "postgres://tako:********@127.0.0.1:5432/app"
    )
  })
})

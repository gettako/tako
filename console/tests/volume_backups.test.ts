import { describe, expect, test } from "bun:test"

import {
  createVolumeBackupConfig,
  deleteVolumeBackup,
  deleteVolumeBackupConfig,
  formatBackupBytes,
  getVolumeBackupConfigs,
  getVolumeBackups,
  restoreVolumeBackup,
  triggerVolumeBackup,
  updateVolumeBackupConfig,
} from "@/services/volume-backups.service"

describe("Per-service volume backups (#33)", () => {
  test("formatBackupBytes formats byte counts cleanly", () => {
    expect(formatBackupBytes(0)).toBe("0 B")
    expect(formatBackupBytes(512)).toBe("512 B")
    expect(formatBackupBytes(2048)).toBe("2.0 KB")
    expect(formatBackupBytes(5 * 1024 * 1024)).toBe("5.0 MB")
    expect(formatBackupBytes(2.5 * 1024 * 1024 * 1024)).toBe("2.50 GB")
  })

  test("volume backup service calls all 8 Core API endpoints with expected paths and methods", async () => {
    const originalFetch = globalThis.fetch
    const calls: { method: string; url: string }[] = []

    const sampleConfig = {
      id: "cfg-1",
      serviceId: "svc-1",
      volumeSource: "pg-data",
      volumeTarget: "/var/lib/postgresql/data",
      volumeType: "volume",
      enabled: true,
      cronSchedule: "0 3 * * *",
      retentionCount: 7,
      destinationBucketId: "bkt-1",
      prefix: "api/volumes",
      lastBackupAt: "",
      lastBackupStatus: "",
      createdAt: "2026-01-01T00:00:00Z",
      updatedAt: "2026-01-01T00:00:00Z",
    }

    const sampleBackup = {
      id: "bak-1",
      serviceId: "svc-1",
      configId: "cfg-1",
      volumeSource: "pg-data",
      volumeTarget: "/var/lib/postgresql/data",
      volumeType: "volume",
      filename: "pg-data-20260101.tar.gz",
      s3Key: "api/volumes/pg-data-20260101.tar.gz",
      destinationBucketId: "bkt-1",
      sizeBytes: 4096,
      checksum: "sha256:abcdef1234567890",
      status: "completed",
      storageSource: "s3",
      createdAt: "2026-01-01T03:00:00Z",
    }

    globalThis.fetch = (async (
      input: RequestInfo | URL,
      init?: RequestInit
    ) => {
      const url = String(input)
      const method = init?.method || "GET"
      calls.push({ method, url })

      if (url.endsWith("/volume-backups/configs") && method === "GET") {
        return new Response(JSON.stringify([sampleConfig]), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        })
      }
      if (
        url.includes("/volume-backups/configs") &&
        (method === "POST" || method === "PUT")
      ) {
        return new Response(JSON.stringify(sampleConfig), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        })
      }
      if (url.endsWith("/volume-backups") && method === "GET") {
        return new Response(JSON.stringify([sampleBackup]), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        })
      }
      if (url.endsWith("/trigger") || url.endsWith("/restore")) {
        return new Response(JSON.stringify(sampleBackup), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        })
      }
      return new Response(JSON.stringify({}), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      })
    }) as typeof fetch

    try {
      const configs = await getVolumeBackupConfigs("svc-1")
      expect(configs).toHaveLength(1)
      expect(configs[0].volumeSource).toBe("pg-data")

      await createVolumeBackupConfig("svc-1", {
        volumeSource: "pg-data",
        volumeTarget: "/var/lib/postgresql/data",
        volumeType: "volume",
        enabled: true,
        cronSchedule: "0 3 * * *",
        retentionCount: 7,
        destinationBucketId: "bkt-1",
        prefix: "api/volumes",
      })
      await updateVolumeBackupConfig("svc-1", "cfg-1", {
        volumeSource: "pg-data",
        volumeTarget: "/var/lib/postgresql/data",
        volumeType: "volume",
        enabled: false,
        cronSchedule: "0 4 * * *",
        retentionCount: 14,
        destinationBucketId: "bkt-1",
        prefix: "api/volumes",
      })
      await deleteVolumeBackupConfig("svc-1", "cfg-1")

      const backups = await getVolumeBackups("svc-1")
      expect(backups).toHaveLength(1)
      expect(backups[0].sizeBytes).toBe(4096)

      await triggerVolumeBackup("svc-1", { configId: "cfg-1" })
      await restoreVolumeBackup("svc-1", "bak-1")
      await deleteVolumeBackup("svc-1", "bak-1")

      expect(
        calls.map((c) => `${c.method} ${c.url.replace(/^.*\/api\/v1/, "")}`)
      ).toEqual([
        "GET /services/svc-1/volume-backups/configs",
        "POST /services/svc-1/volume-backups/configs",
        "PUT /services/svc-1/volume-backups/configs/cfg-1",
        "DELETE /services/svc-1/volume-backups/configs/cfg-1",
        "GET /services/svc-1/volume-backups",
        "POST /services/svc-1/volume-backups/trigger",
        "POST /services/svc-1/volume-backups/bak-1/restore",
        "DELETE /services/svc-1/volume-backups/bak-1",
      ])
    } finally {
      globalThis.fetch = originalFetch
    }
  })
})

import { afterEach, expect, it } from "bun:test"

import { auditLogsToCsv, getAllAuditLogs } from "../services/audit.service"

const originalFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = originalFetch
})

const entry = (id: number) => ({
  id: `aud-${id}`,
  actor: { id: "usr-1", name: 'Budi "B"', email: "" },
  action: "deploy_service",
  targetType: "service",
  targetId: "api",
  targetName: "api",
  ipAddress: "",
  timestamp: "2026-01-01T00:00:00Z",
})

// #424: the export was the first 200 entries, and nothing said so.
it("exports every matching entry, also when new ones arrive meanwhile", async () => {
  const log = Array.from({ length: 450 }, (_, i) => entry(i))
  const asked: string[] = []
  globalThis.fetch = (async (input: RequestInfo | URL) => {
    const url = new URL(String(input), "http://tako.test")
    asked.push(url.search)
    const offset = Number(url.searchParams.get("offset") ?? 0)
    const page = log.slice(offset, offset + 200)
    log.unshift(entry(1000 + asked.length))
    return Response.json(page)
  }) as typeof fetch

  const entries = await getAllAuditLogs({ search: "api", status: "" })
  const ids = entries.map((e) => e.id)
  expect(new Set(ids).size).toBe(ids.length)
  expect(ids).toEqual(Array.from({ length: 450 }, (_, i) => `aud-${i}`))
  expect(asked).toEqual([
    "?limit=200&search=api",
    "?limit=200&offset=200&search=api",
    "?limit=200&offset=400&search=api",
  ])

  const lines = auditLogsToCsv(entries).split("\n")
  expect(lines).toHaveLength(451)
  expect(lines[1]).toContain('"Budi ""B"""')
})

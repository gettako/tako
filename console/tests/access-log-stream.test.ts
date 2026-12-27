import { describe, expect, it } from "bun:test"

import type { ApiAccessLog } from "@/lib/api"
import {
  p95DurationMs,
  pickForMap,
  pulseColor,
  requestsPerSecond,
  takeNewEvents,
} from "@/lib/access-log-stream"

const NOW = Date.parse("2026-12-18T10:00:30Z")

function row(overrides: Partial<ApiAccessLog> = {}): ApiAccessLog {
  return {
    timestamp: "2026-12-18T10:00:00Z",
    clientIp: "203.0.113.7",
    method: "GET",
    path: "/",
    protocol: "HTTP/2.0",
    statusCode: 200,
    durationMs: 10,
    routerName: "r",
    serviceName: "s",
    userAgent: "ua",
    nodeId: "node-1",
    ...overrides,
  }
}

describe("access log stream", () => {
  it("never reports the same log line twice", () => {
    const seen = new Set<string>()
    const first = takeNewEvents(seen, [row(), row({ path: "/a" })])
    expect(first).toHaveLength(2)

    const again = takeNewEvents(seen, [row(), row({ path: "/a" })])
    expect(again).toHaveLength(0)

    const next = takeNewEvents(seen, [row(), row({ path: "/b" })])
    expect(next.map((e) => e.path)).toEqual(["/b"])
  })

  it("keeps the server timestamp and orders oldest first", () => {
    const events = takeNewEvents(new Set(), [
      row({ timestamp: "2026-12-18T10:00:05Z", path: "/late" }),
      row({ timestamp: "2026-12-18T10:00:01Z", path: "/early" }),
    ])
    expect(events.map((e) => e.path)).toEqual(["/early", "/late"])
    expect(events[0].timestamp).toBe("2026-12-18T10:00:01Z")
  })

  it("computes p95 and throughput from real requests only", () => {
    const rows = Array.from({ length: 20 }, (_, i) =>
      row({
        path: `/${i}`,
        durationMs: i + 1,
        timestamp: "2026-12-18T10:00:10Z",
      })
    )
    const events = takeNewEvents(new Set(), rows)
    expect(p95DurationMs(events, NOW)).toBe(19)
    expect(requestsPerSecond(events, NOW)).toBe(0.3)
  })

  it("reports nothing, not zero, when there is no traffic in the window", () => {
    expect(p95DurationMs([], NOW)).toBeNull()
    expect(requestsPerSecond([], NOW)).toBeNull()

    const old = takeNewEvents(new Set(), [
      row({ timestamp: "2026-12-18T09:00:00Z" }),
    ])
    expect(p95DurationMs(old, NOW)).toBeNull()
    expect(requestsPerSecond(old, NOW)).toBeNull()
  })
})

describe("requests on the map", () => {
  const attack = { id: "e1", result: "passed" } as const

  it("shows attacks before others, on top of them", () => {
    const rows = Array.from({ length: 9 }, (_, i) =>
      row({ path: `/${i}`, fugu: i === 1 || i === 3 ? attack : undefined })
    )
    const events = takeNewEvents(new Set(), rows)
    expect(pickForMap(events).map((ev) => ev.path)).toEqual([
      "/7",
      "/8",
      "/1",
      "/3",
    ])
  })

  it("keeps red for attacks", () => {
    expect(pulseColor({ statusCode: 200, fugu: attack })).toContain("danger")
    expect(pulseColor({ statusCode: 500 })).toContain("warn")
    expect(pulseColor({ statusCode: 403 })).toContain("warn")
    expect(pulseColor({ statusCode: 200 })).toContain("ok")
  })
})

import { describe, expect, test } from "bun:test"

import { formatSpan, healthSegments } from "@/lib/health-history"
import type { HealthState } from "@/types/platform"

const at = (ms: number, state: HealthState) => ({
  state,
  at: new Date(ms).toISOString(),
})

describe("health history", () => {
  test("cuts the changes to the period", () => {
    const changes = [
      at(0, "down"),
      at(500, "running"),
      at(1500, "restarting"),
      at(1600, "running"),
    ]
    expect(healthSegments(changes, 1000, 2000)).toEqual([
      { state: "running", left: 0, width: 50 },
      { state: "restarting", left: 50, width: 10 },
      { state: "running", left: 60, width: 40 },
    ])
    expect(healthSegments([at(1750, "running")], 1000, 2000)).toEqual([
      { state: "running", left: 75, width: 25 },
    ])
    expect(healthSegments([], 1000, 2000)).toEqual([])
  })

  test("formats how long a state lasted", () => {
    const minute = 60_000
    expect(formatSpan(-5)).toBe("0s")
    expect(formatSpan(42_000)).toBe("42s")
    expect(formatSpan(5 * minute)).toBe("5m")
    expect(formatSpan(200 * minute)).toBe("3h 20m")
    expect(formatSpan(48 * 60 * minute)).toBe("2d")
    expect(formatSpan(52 * 60 * minute)).toBe("2d 4h")
  })
})

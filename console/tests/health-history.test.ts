import { describe, expect, test } from "bun:test"

import { describeSlot, formatSpan, healthSlots } from "@/lib/health-history"
import type { HealthState } from "@/types/platform"

const at = (ms: number, state: HealthState) => ({
  state,
  at: new Date(ms).toISOString(),
})

describe("health history", () => {
  const minute = 60_000
  const colors = (slots: ReturnType<typeof healthSlots>): unknown[] =>
    slots.map((slot) => slot.spans[0]?.state)

  test("a short outage colors its slot and only that one", () => {
    const changes = [
      at(0, "running"),
      at(70 * minute, "down"),
      at(72 * minute, "running"),
    ]
    const slots = healthSlots(changes, 0, 180 * minute, 3)
    expect(colors(slots)).toEqual(["running", "down", "running"])
    expect(describeSlot(slots[1])).toBe("Down 2m, Running 58m")
  })

  test("the worst trouble wins, and without trouble the longest state", () => {
    const changes = [
      at(0, "restarting"),
      at(50 * minute, "down"),
      at(60 * minute, "deploying"),
      at(65 * minute, "running"),
    ]
    const slots = healthSlots(changes, 0, 120 * minute, 2)
    expect(colors(slots)).toEqual(["down", "running"])
    expect(describeSlot(slots[1])).toBe("Running 55m, Deploying 5m")
  })

  test("starts from the state before the period, and time before the first change has no data", () => {
    expect(
      colors(healthSlots([at(0, "down"), at(1500, "running")], 1000, 3000, 2))
    ).toEqual(["down", "running"])
    const late = healthSlots([at(2500, "running")], 1000, 3000, 2)
    expect(colors(late)).toEqual([undefined, "running"])
    expect(describeSlot(late[0])).toBe("No data")
  })

  test("formats how long a state lasted", () => {
    expect(formatSpan(-5)).toBe("0s")
    expect(formatSpan(42_000)).toBe("42s")
    expect(formatSpan(5 * minute)).toBe("5m")
    expect(formatSpan(200 * minute)).toBe("3h 20m")
    expect(formatSpan(48 * 60 * minute)).toBe("2d")
    expect(formatSpan(52 * 60 * minute)).toBe("2d 4h")
  })
})

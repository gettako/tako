import { afterAll, beforeAll, describe, expect, test } from "bun:test"

import {
  addMonths,
  formatDateTime,
  monthGrid,
  nextHour,
  parseClock,
  withClock,
  zoneOf,
} from "@/lib/date-time"

describe("dates in the zone of the browser", () => {
  const before = process.env.TZ
  beforeAll(() => void (process.env.TZ = "America/New_York"))
  afterAll(() => void (process.env.TZ = before ?? "UTC"))

  test("a month starts on its Monday and has six weeks", () => {
    // 1 January 2027 is a Friday.
    const weeks = monthGrid(new Date(2027, 0, 31, 23))
    expect(weeks).toHaveLength(6)
    expect(weeks[0][0]).toEqual(new Date(2026, 11, 28))
    expect(weeks[0][4]).toEqual(new Date(2027, 0, 1))
    // The change of the clocks in March repeats and skips no day.
    const march = monthGrid(new Date(2027, 2, 1)).flat()
    expect(new Set(march.map(String)).size).toBe(42)
    expect(march.every((day) => day.getHours() === 0)).toBe(true)
  })

  test("a shorter month ends the jump on its last day", () => {
    expect(addMonths(new Date(2027, 0, 31), 1)).toEqual(new Date(2027, 1, 28))
    expect(addMonths(new Date(2027, 0, 15), -1)).toEqual(new Date(2026, 11, 15))
  })

  test("reads a typed time", () => {
    expect(["9", "9:30", "0930", "23.59", " 00:00 "].map(parseClock)).toEqual([
      540, 570, 570, 1439, 0,
    ])
    for (const wrong of ["", "24:00", "12:60", "9:3", "ab"]) {
      expect(parseClock(wrong)).toBeUndefined()
    }
  })

  test("keeps the time on the clock when the zone changes", () => {
    const winter = withClock(new Date(2027, 0, 5), 22 * 60)
    const summer = withClock(new Date(2027, 6, 5), 22 * 60)
    expect(winter.toISOString()).toBe("2027-01-06T03:00:00.000Z")
    expect(summer.toISOString()).toBe("2027-07-06T02:00:00.000Z")
    expect([zoneOf(winter), zoneOf(summer)]).toEqual(["GMT-5", "GMT-4"])
    expect(formatDateTime(winter)).toBe("5 Jan 2027, 22:00")
    expect(nextHour(winter).getTime() - winter.getTime()).toBe(3_600_000)
  })
})

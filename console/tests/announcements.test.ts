import { describe, expect, test } from "bun:test"

import {
  describeMaintenance,
  describeMoment,
  isOver,
  readUtc,
} from "@/lib/announcements"

const at = (time: string) => readUtc(`2027-01-05T${time}`)

describe("announcements of a status page", () => {
  test("reads a field as UTC", () => {
    expect(at("22:00")).toBe(Date.UTC(2027, 0, 5, 22) / 1000)
    expect(readUtc("")).toBeNaN()
  })

  test("writes times like the page", () => {
    const window = { starts: at("22:00"), ends: at("23:30") }
    expect(describeMoment(window.starts)).toBe("22:00 UTC on 5 January 2027")
    const span = "22:00 to 23:30 UTC on 5 January 2027"
    expect(describeMaintenance(window, at("21:59"))).toBe(`Planned: ${span}`)
    expect(describeMaintenance(window, at("22:00"))).toBe(
      `In progress: ${span}`
    )
    expect(describeMaintenance(window, at("23:30"))).toBe(`Done: ${span}`)
    expect(
      describeMaintenance(
        { starts: at("22:00"), ends: readUtc("2027-01-06T01:00") },
        at("10:00")
      )
    ).toBe(
      "Planned: 22:00 UTC on 5 January 2027 to 01:00 UTC on 6 January 2027"
    )
  })

  test("knows what is over", () => {
    const it = { id: "a", title: "A", services: [] }
    const update = { text: "Text", at: 1 }
    const problem = (status: "fixing" | "fixed") => ({
      ...it,
      updates: [
        { ...update, status },
        { ...update, status: "investigating" as const },
      ],
    })
    expect(isOver(problem("fixing"), 2)).toBe(false)
    expect(isOver(problem("fixed"), 2)).toBe(true)
    const maintenance = {
      ...it,
      maintenance: { starts: 10, ends: 20 },
      updates: [update],
    }
    expect(isOver(maintenance, 19)).toBe(false)
    expect(isOver(maintenance, 20)).toBe(true)
  })
})

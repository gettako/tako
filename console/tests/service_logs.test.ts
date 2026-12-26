import { describe, expect, it } from "bun:test"

import { formatLogTime, parseServiceLogs } from "../lib/service-logs"

describe("parseServiceLogs", () => {
  it("puts stdout and stderr back in order", () => {
    const entries = parseServiceLogs(
      [
        "2026-12-22T11:00:00.000000001Z starting",
        "2026-12-22T11:00:02.000000000Z ready\r",
        "",
        "2026-12-22T11:00:01.500000000Z Warning: slow disk",
        "2026-12-22T11:00:03.000000000Z Fatal: gone",
        "",
      ].join("\n")
    )
    expect(entries.map((e) => [e.level, e.message.trim()])).toEqual([
      ["info", "starting"],
      ["warn", "Warning: slow disk"],
      ["info", "ready"],
      ["error", "Fatal: gone"],
    ])
  })

  // #496
  it("leaves out the colors of a terminal", () => {
    const [entry] = parseServiceLogs(
      "2026-12-22T11:00:00.000000001Z \x1b[1;32mINFO\x1b[0m [web] ready"
    )
    expect(entry.message).toBe("INFO [web] ready")
  })

  it("keeps lines without a timestamp and handles an empty log", () => {
    expect(parseServiceLogs("one\ntwo\n").map((e) => e.message)).toEqual([
      "one",
      "two",
    ])
    expect(parseServiceLogs("\n")).toEqual([])
  })

  it("formats the time without the nanoseconds", () => {
    expect(formatLogTime("2026-12-22T11:00:00.123456789Z")).toMatch(
      /^2026-12-2\d \d\d:\d\d:00$/
    )
    expect(formatLogTime("")).toBe("")
  })
})

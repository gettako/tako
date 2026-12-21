import { describe, expect, it } from "bun:test"

import { lastExitLabel } from "@/lib/container"

describe("lastExitLabel", () => {
  it("says so when the container never exited", () => {
    expect(
      lastExitLabel({ exitCode: 0, oomKilled: false, finishedAt: undefined })
    ).toBe("Never exited")
  })

  it("shows the exit code", () => {
    expect(
      lastExitLabel({
        exitCode: 1,
        oomKilled: false,
        finishedAt: "2026-12-21T10:00:00Z",
      })
    ).toBe("Exit 1")
  })

  it("does not call exit 137 an OOM kill unless Docker says so", () => {
    const base = { exitCode: 137, finishedAt: "2026-12-21T10:00:00Z" }
    expect(lastExitLabel({ ...base, oomKilled: false })).toBe("Exit 137")
    expect(lastExitLabel({ ...base, oomKilled: true })).toBe("Out of memory")
  })
})

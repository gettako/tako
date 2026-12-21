import { describe, expect, it } from "bun:test"
import { formatBytes } from "@/lib/adapters"

describe("formatBytes", () => {
  it("uses the largest unit that keeps the number above 1", () => {
    expect(formatBytes(0)).toBe("0 B")
    expect(formatBytes(512)).toBe("512 B")
    expect(formatBytes(1024)).toBe("1 KB")
    expect(formatBytes(1536)).toBe("1.5 KB")
    expect(formatBytes(14 * 1024 * 1024)).toBe("14 MB")
    expect(formatBytes(2.25 * 1024 * 1024 * 1024)).toBe("2.3 GB")
  })

  it("keeps one decimal below 10 and none from 10 up", () => {
    expect(formatBytes(1.26 * 1024 * 1024)).toBe("1.3 MB")
    expect(formatBytes(12.6 * 1024 * 1024)).toBe("13 MB")
  })
})

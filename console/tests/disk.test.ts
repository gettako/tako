import { expect, it } from "bun:test"

import { buildCacheIsLarge, logsAreLarge } from "../lib/disk"

it("the build cache is large from a quarter of the disk", () => {
  const gb = 1024 ** 3
  expect(buildCacheIsLarge(10 * gb, 40)).toBe(true)
  expect(buildCacheIsLarge(10 * gb - 1, 40)).toBe(false)
  expect(buildCacheIsLarge(gb, 0)).toBe(false) // the size of the disk is unknown
})

it("logs are large at a tenth of the disk", () => {
  expect(logsAreLarge(4 * 1024 ** 3, 40)).toBe(true)
  expect(logsAreLarge(4 * 1024 ** 3 - 1, 40)).toBe(false)
  expect(logsAreLarge(-1, 40)).toBe(false)
})

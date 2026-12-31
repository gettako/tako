import { describe, expect, it } from "bun:test"

import { dropIndex, moveItem } from "@/components/ui/sortable"

describe("a sortable list", () => {
  it("moves one item and keeps the rest in order", () => {
    const ids = ["a", "b", "c"]
    expect(moveItem(ids, "a", 2)).toEqual(["b", "c", "a"])
    expect(moveItem(ids, "c", 0)).toEqual(["c", "a", "b"])
    expect(moveItem(ids, "a", -1)).toEqual(ids)
    expect(moveItem(ids, "c", 3)).toEqual(ids)
  })

  it("drops past the middle of an item, however tall it is", () => {
    const heights = [40, 200, 40]
    const at = (y: number) => dropIndex(heights, y)
    expect([-50, 19, 21, 139, 141, 259, 261, 900].map(at)).toEqual([
      0, 0, 1, 1, 2, 2, 3, 3,
    ])
    expect(dropIndex([], 10)).toBe(0)
  })
})

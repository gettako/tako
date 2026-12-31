import { describe, expect, it } from "bun:test"

import {
  dropIndex,
  edgePull,
  moveItem,
  stepPlace,
} from "@/components/ui/sortable"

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

  it("steps over the places where an item cannot stay", () => {
    const any = (to: number) => to
    expect(stepPlace(1, 1, 3, any)).toBe(2)
    expect(stepPlace(3, 1, 3, any)).toBe(3)
    expect(stepPlace(0, -1, 3, any)).toBe(0)
    const ends = (to: number) => (to < 3 ? 0 : 5)
    expect(stepPlace(0, 1, 5, ends)).toBe(5)
    expect(stepPlace(5, -1, 5, ends)).toBe(0)
  })

  it("scrolls at an edge only toward more of the list", () => {
    const view = { top: 50, bottom: 750 }
    const long = { top: -200, bottom: 1200 }
    const pull = (y: number, startY: number, list = long) =>
      edgePull(y, startY, view, list)
    expect(pull(400, 300)).toBe(0)
    expect(pull(722, 300)).toBe(0.5)
    expect(pull(900, 300)).toBe(1)
    expect(pull(78, 300)).toBe(-0.5)
    // Away from the edge where it began.
    expect(pull(722, 740)).toBe(0)
    expect(pull(78, 60)).toBe(0)
    // The end of the list is in sight.
    expect(pull(722, 300, { top: -200, bottom: 740 })).toBe(0)
    expect(pull(78, 300, { top: 60, bottom: 1200 })).toBe(0)
  })
})

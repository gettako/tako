import { describe, expect, it } from "bun:test"

import {
  addService,
  carriedBy,
  fromLayout,
  groupOf,
  groupPlace,
  inOrder,
  removeItem,
  toLayout,
  type LayoutItem,
} from "@/lib/status-page-layout"

const PAGE = {
  services: ["b", "a", "x", "c", "d"],
  groups: [
    { name: "One", services: ["b", "a"], folded: false },
    { name: "Two", services: ["d", "c"], folded: true },
  ],
}
const layout = toLayout(PAGE)
const ids = (items: LayoutItem[]) => items.map((it) => it.id).join(" ")
describe("the layout of a status page", () => {
  it("is one list with the services without a group on top", () => {
    expect(ids(layout)).toBe("x group-0 b a group-1 d c")
    expect(fromLayout(layout)).toEqual({
      services: ["x", "b", "a", "d", "c"],
      groups: PAGE.groups,
    })
    expect(ids(toLayout({ services: ["a"] }))).toBe("a")
  })

  it("drops a group between groups only", () => {
    expect(carriedBy(layout, "group-0")).toEqual(["b", "a"])
    expect(carriedBy(layout, "x")).toEqual([])
    const others = inOrder(layout, ["x", "group-1", "d", "c"])
    expect([0, 1, 2, 3, 4].map((to) => groupPlace(others, to))).toEqual([
      1, 1, 1, 4, 4,
    ])
  })

  it("knows the group of a service", () => {
    expect(groupOf(layout, "x")).toBeNull()
    expect(groupOf(layout, "c")).toBe("group-1")
  })

  it("adds a service above the groups, and keeps those of a removed group", () => {
    expect(ids(addService(layout, "n"))).toBe("x n group-0 b a group-1 d c")
    expect(ids(removeItem(layout, "group-1"))).toBe("x d c group-0 b a")
    expect(ids(removeItem(layout, "b"))).toBe("x group-0 a group-1 d c")
  })
})

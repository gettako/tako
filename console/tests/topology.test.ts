import { describe, expect, test } from "bun:test"

import {
  CARD_WIDTH,
  defaultPositions,
  describeIngress,
  fitView,
  groupByProject,
  linkLength,
  linkPath,
  parseLayout,
  zoomAt,
} from "@/lib/topology"
import type { ProjectService } from "@/types/platform"

const service = (name: string, projectId: string, domains = 0) =>
  ({
    id: name,
    name,
    projectId,
    domains: Array.from({ length: domains }, (_, i) => ({ domain: `${i}` })),
  }) as unknown as ProjectService

describe("topology", () => {
  test("measures a line, so a farther worker's heartbeat takes longer", () => {
    expect(linkLength("M 0 0 C 50 0, 50 0, 100 0")).toBeCloseTo(100, 3)
    expect(linkLength("M -10.5 0 C -10.5 20, -10.5 40, -10.5 60")).toBeCloseTo(
      60,
      3
    )
    const size = { width: CARD_WIDTH, height: 200 }
    const to = (y: number) =>
      linkLength(
        linkPath({ x: 0, y: 0, ...size }, { x: CARD_WIDTH + 176, y, ...size })
      )
    expect(to(0)).toBeCloseTo(176, 3)
    expect(to(248)).toBeGreaterThan(Math.hypot(176, 248))
    expect(to(496)).toBeGreaterThan(to(248))
  })

  test("groups by project in name order whatever order the API uses", () => {
    const projects = [
      { id: "2", name: "Shop" },
      { id: "1", name: "Blog" },
    ]
    const services = [
      service("web", "2"),
      service("db", "2"),
      service("cms", "1"),
    ]
    const shape = (list: ProjectService[]) =>
      groupByProject(list, projects).map((g) => [
        g.projectName,
        g.services.map((s) => s.name),
      ])
    expect(shape(services)).toEqual([
      ["Blog", ["cms"]],
      ["Shop", ["db", "web"]],
    ])
    expect(shape([...services].reverse())).toEqual(shape(services))
  })

  test("says whether the domains on a node are routed", () => {
    const services = [service("a", "1", 2), service("b", "1", 1)]
    const on = { ingressStatus: "active", agentConnected: true } as const
    const down = { ingressStatus: "degraded", agentConnected: true } as const
    expect(describeIngress(on, services)).toBe(
      "Ingress active, routes 3 domains"
    )
    expect(describeIngress(down, services)).toBe("3 domains not routed")
    expect(describeIngress(down, [])).toBe("No domains")
    expect(describeIngress({ ...on, agentConnected: false }, services)).toBe(
      "Ingress unknown, 3 domains"
    )
  })
})

describe("topology canvas", () => {
  const heights = { m: 100, a: 80, b: 60 }

  test("puts the master left and the workers right, or below it on a phone", () => {
    const wide = defaultPositions("m", ["a", "b"], heights, false)
    expect(wide.m).toEqual({ x: 0, y: 0 })
    expect(wide.a.x).toBeGreaterThan(CARD_WIDTH)
    expect(wide.b).toEqual({ x: wide.a.x, y: 128 })

    const narrow = defaultPositions("m", ["a", "b"], heights, true)
    expect(narrow.a.y).toBeGreaterThan(heights.m)
    expect(narrow.b.y).toBeGreaterThan(narrow.a.y + heights.a)
    expect(narrow.a.x).toBeLessThan(CARD_WIDTH)
  })

  test("lines leave and arrive on the sides that face each other", () => {
    const card = (x: number, y: number) => ({ x, y, width: 100, height: 50 })
    const ends = (to: { x: number; y: number }) => {
      const n = linkPath(card(0, 0), card(to.x, to.y))
        .match(/-?[\d.]+/g)!
        .map(Number)
      return [n.slice(0, 2), n.slice(-2)]
    }
    expect(ends({ x: 300, y: 0 })).toEqual([
      [100, 20],
      [300, 20],
    ])
    expect(ends({ x: -300, y: 0 })).toEqual([
      [0, 20],
      [-200, 20],
    ])
    expect(ends({ x: 0, y: 200 })).toEqual([
      [50, 50],
      [50, 200],
    ])
    expect(ends({ x: 0, y: -200 })).toEqual([
      [50, 0],
      [50, -150],
    ])
    expect(ends({ x: 32, y: 200 })).toEqual([
      [12, 50],
      [32, 220],
    ])
  })

  test("fits all cards, without enlarging them or going below the given zoom", () => {
    const canvas = { width: 1000, height: 600 }
    expect(fitView([{ x: 0, y: 0, width: 100, height: 50 }], canvas).zoom).toBe(
      1
    )

    const cards = [
      { x: -500, y: 0, width: 300, height: 100 },
      { x: 2000, y: 900, width: 300, height: 100 },
    ]
    const view = fitView(cards, canvas)
    for (const c of cards) {
      expect(view.x + c.x * view.zoom).toBeGreaterThanOrEqual(0)
      expect(view.x + (c.x + c.width) * view.zoom).toBeLessThanOrEqual(1000)
      expect(view.y + c.y * view.zoom).toBeGreaterThanOrEqual(0)
      expect(view.y + (c.y + c.height) * view.zoom).toBeLessThanOrEqual(600)
    }

    const readable = fitView(cards, canvas, 0.75)
    expect(readable.zoom).toBe(0.75)
    expect(readable.x + -500 * 0.75).toBe(16)
  })

  test("zooms around the pointer and stops at the limits", () => {
    const at = { x: 300, y: 200 }
    const view = zoomAt({ x: 100, y: 100, zoom: 1 }, at, 1.5)
    expect(view).toEqual({ x: 0, y: 50, zoom: 1.5 })
    expect(zoomAt(view, at, 100).zoom).toBe(2)
    expect(zoomAt(view, at, 0.0001).zoom).toBe(0.2)
  })

  test("ignores a saved layout it cannot use", () => {
    const empty = { wide: {}, narrow: {} }
    expect(parseLayout(null)).toEqual(empty)
    expect(parseLayout("{oops")).toEqual(empty)
    expect(parseLayout("null")).toEqual(empty)
    expect(
      parseLayout('{"wide":{"a":{"x":1,"y":2},"b":{"x":"1"},"c":null}}')
    ).toEqual({ wide: { a: { x: 1, y: 2 } }, narrow: {} })
  })
})

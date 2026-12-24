import type { ClusterNode, Project, ProjectService } from "@/types/platform"

export interface ServiceGroup {
  projectId: string
  projectName: string
  services: ProjectService[]
}

/** Services grouped by project, both in name order so the layout never moves. */
export function groupByProject(
  services: ProjectService[],
  projects: Pick<Project, "id" | "name">[]
): ServiceGroup[] {
  const names = new Map(projects.map((p) => [p.id, p.name]))
  const groups = new Map<string, ServiceGroup>()
  for (const service of services) {
    const id = service.projectId
    const group = groups.get(id) ?? {
      projectId: id,
      projectName: names.get(id) ?? "Unknown project",
      services: [],
    }
    group.services.push(service)
    groups.set(id, group)
  }
  for (const group of groups.values()) {
    group.services.sort((a, b) => a.name.localeCompare(b.name))
  }
  return [...groups.values()].sort((a, b) =>
    a.projectName.localeCompare(b.projectName)
  )
}

/** What the node's ingress does with the domains of the services on it. */
export function describeIngress(
  node: Pick<ClusterNode, "ingressStatus" | "agentConnected">,
  services: Pick<ProjectService, "domains">[]
): string {
  const count = services.reduce((n, s) => n + (s.domains?.length ?? 0), 0)
  const domains =
    count === 0 ? "no domains" : `${count} domain${count === 1 ? "" : "s"}`
  // The last report says nothing about a node that stopped reporting.
  if (!node.agentConnected) return `Ingress unknown, ${domains}`
  if (node.ingressStatus === "disabled" || node.ingressStatus === "degraded") {
    return count === 0 ? "No domains" : `${domains} not routed`
  }
  return `Ingress active, routes ${domains}`
}

export interface Point {
  x: number
  y: number
}

export interface Size {
  width: number
  height: number
}

/** Pan in screen pixels, then zoom. */
export interface View extends Point {
  zoom: number
}

export const CARD_WIDTH = 320
export const MIN_ZOOM = 0.2
export const MAX_ZOOM = 2

// Where a line meets a card: the height of the node's name.
const NAME_Y = 20
// Leaves room for the heartbeat text above each card.
const CARD_GAP = 48

/**
 * Where the cards are until someone moves them: the master left and the workers right, in the
 * given order. On a narrow canvas the workers are below the master instead.
 */
export function defaultPositions(
  masterId: string | undefined,
  workerIds: string[],
  heights: Record<string, number>,
  narrow: boolean
): Record<string, Point> {
  const positions: Record<string, Point> = {}
  let y = 0
  let x = 0
  if (masterId) {
    positions[masterId] = { x: 0, y: 0 }
    x = narrow ? 32 : CARD_WIDTH + 176
    if (narrow) y = (heights[masterId] ?? 0) + CARD_GAP
  }
  for (const id of workerIds) {
    positions[id] = { x, y }
    y += (heights[id] ?? 0) + CARD_GAP
  }
  return positions
}

/** A smooth line from the master's card to a worker's, leaving by the side that faces it. */
export function linkPath(from: Point & Size, to: Point & Size): string {
  const curve = (a: Point, c1: Point, c2: Point, b: Point) =>
    `M ${a.x} ${a.y} C ${c1.x} ${c1.y}, ${c2.x} ${c2.y}, ${b.x} ${b.y}`
  const room = 24

  const right = to.x >= from.x + from.width + room
  if (right || to.x + to.width <= from.x - room) {
    const a = { x: right ? from.x + from.width : from.x, y: from.y + NAME_Y }
    const b = { x: right ? to.x : to.x + to.width, y: to.y + NAME_Y }
    const middle = (a.x + b.x) / 2
    return curve(a, { x: middle, y: a.y }, { x: middle, y: b.y }, b)
  }

  const below = to.y >= from.y
  const startY = below ? from.y + from.height : from.y
  // Down the free strip on the left, past the cards in between.
  if (below && to.x >= from.x + room) {
    const a = { x: from.x + 12, y: startY }
    const b = { x: to.x, y: to.y + NAME_Y }
    return curve(a, { x: a.x, y: b.y }, { x: a.x, y: b.y }, b)
  }
  const a = { x: from.x + from.width / 2, y: startY }
  const b = { x: to.x + to.width / 2, y: below ? to.y : to.y + to.height }
  const middle = (a.y + b.y) / 2
  return curve(a, { x: a.x, y: middle }, { x: b.x, y: middle }, b)
}

/** The length of a line from linkPath, in canvas pixels. */
export function linkLength(path: string): number {
  const [ax, ay, bx, by, cx, cy, dx, dy] = (
    path.match(/-?[\d.]+(?:e-?\d+)?/g) ?? []
  ).map(Number)
  const at = (t: number, a: number, b: number, c: number, d: number) =>
    (1 - t) ** 3 * a +
    3 * (1 - t) ** 2 * t * b +
    3 * (1 - t) * t ** 2 * c +
    t ** 3 * d
  const steps = 32
  let length = 0
  let x = ax
  let y = ay
  for (let i = 1; i <= steps; i++) {
    const nextX = at(i / steps, ax, bx, cx, dx)
    const nextY = at(i / steps, ay, by, cy, dy)
    length += Math.hypot(nextX - x, nextY - y)
    x = nextX
    y = nextY
  }
  return length
}

/** Canvas pixels a heartbeat covers in a second, the same on every line. */
export const HEARTBEAT_SPEED = 45

/**
 * The view that shows all cards, never enlarged. Cards that would need less than minZoom start at
 * the top left instead.
 */
export function fitView(
  cards: (Point & Size)[],
  canvas: Size,
  minZoom = MIN_ZOOM
): View {
  if (cards.length === 0) return { x: 0, y: 0, zoom: 1 }
  const pad = 16
  const left = Math.min(...cards.map((c) => c.x))
  const top = Math.min(...cards.map((c) => c.y)) - 24 // the heartbeat text
  const width = Math.max(...cards.map((c) => c.x + c.width)) - left
  const height = Math.max(...cards.map((c) => c.y + c.height)) - top
  const zoom = Math.max(
    minZoom,
    Math.min(
      1,
      (canvas.width - 2 * pad) / width,
      (canvas.height - 2 * pad) / height
    )
  )
  return {
    x: Math.max(pad, (canvas.width - width * zoom) / 2) - left * zoom,
    y: Math.max(pad, (canvas.height - height * zoom) / 2) - top * zoom,
    zoom,
  }
}

/** Zooms by factor while the canvas point under at stays where it is. */
export function zoomAt(view: View, at: Point, factor: number): View {
  const zoom = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, view.zoom * factor))
  const ratio = zoom / view.zoom
  return {
    x: at.x - (at.x - view.x) * ratio,
    y: at.y - (at.y - view.y) * ratio,
    zoom,
  }
}

/** Card positions someone chose. The two default layouts are arranged separately. */
export interface SavedLayout {
  wide: Record<string, Point>
  narrow: Record<string, Point>
}

export function parseLayout(raw: string | null): SavedLayout {
  const layout: SavedLayout = { wide: {}, narrow: {} }
  try {
    const saved = JSON.parse(raw ?? "{}")
    for (const key of ["wide", "narrow"] as const) {
      for (const [id, p] of Object.entries<Point>(saved?.[key] ?? {})) {
        if (Number.isFinite(p?.x) && Number.isFinite(p?.y)) {
          layout[key][id] = { x: p.x, y: p.y }
        }
      }
    }
  } catch {
    // Unreadable: start from the default layout.
  }
  return layout
}

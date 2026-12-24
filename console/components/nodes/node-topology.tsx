"use client"

import * as React from "react"
import Link from "next/link"
import { ArrowsOutIcon, MinusIcon, PlusIcon } from "@phosphor-icons/react"

import { NodeDrainBadge } from "@/components/nodes/node-drain-badge"
import { NodeIngressBadge } from "@/components/nodes/node-ingress-badge"
import { Button } from "@/components/ui/button"
import { usePlatformData } from "@/context/platform-data-context"
import { STORAGE_KEYS } from "@/lib/api"
import { statusDotClass } from "@/lib/status"
import {
  CARD_WIDTH,
  defaultPositions,
  describeIngress,
  fitView,
  groupByProject,
  HEARTBEAT_SPEED,
  linkLength,
  linkPath,
  parseLayout,
  zoomAt,
  type Point,
  type Size,
  type View,
} from "@/lib/topology"
import { cn } from "@/lib/utils"
import {
  NODE_ROLE,
  type ClusterNode,
  type ProjectService,
} from "@/types/platform"

function ServiceGroups({ services }: { services: ProjectService[] }) {
  const { projects } = usePlatformData()
  if (services.length === 0) {
    return <p className="p-3 text-xs text-muted-foreground">No services</p>
  }
  return (
    <div className="space-y-3 p-3">
      {groupByProject(services, projects).map((group) => (
        <div key={group.projectId}>
          <h3 className="mb-1.5 text-xs text-muted-foreground">
            {group.projectName}
          </h3>
          <ul className="flex flex-wrap gap-1.5">
            {group.services.map((service) => {
              const state =
                service.containerHealth === "unhealthy"
                  ? "unhealthy"
                  : service.status
              return (
                <li key={service.id} className="max-w-full">
                  <Link
                    href={`/projects/${service.projectId}/services/${service.id}`}
                    title={[
                      state,
                      ...(service.domains ?? []).map((d) => d.domain),
                    ].join("\n")}
                    className="flex items-center gap-1.5 border border-border px-2 py-1 text-xs text-foreground hover:bg-muted"
                  >
                    <span
                      className={cn(
                        "size-2 shrink-0",
                        state === "unhealthy"
                          ? "bg-destructive"
                          : statusDotClass(service.status)
                      )}
                    />
                    <span className="truncate">{service.name}</span>
                    {state !== "running" && (
                      <span className="text-muted-foreground">{state}</span>
                    )}
                    <span className="sr-only">
                      {state === "running" && "running"}
                    </span>
                  </Link>
                </li>
              )
            })}
          </ul>
        </div>
      ))}
    </div>
  )
}

function NodeBox({
  node,
  services,
}: {
  node: ClusterNode
  services: ProjectService[]
}) {
  return (
    <section
      aria-label={node.name}
      className={cn(
        "border bg-card",
        node.agentConnected ? "border-border" : "border-destructive"
      )}
    >
      <div className="border-b border-border px-3 py-2.5">
        <div className="flex flex-wrap items-center gap-2">
          <span
            className={cn("size-2 shrink-0", statusDotClass(node.status))}
            title={`Node ${node.status}`}
          />
          <Link
            href={`/nodes/${node.id}`}
            className="min-w-0 truncate text-sm font-medium text-foreground hover:underline"
          >
            {node.name}
          </Link>
          <span className="text-xs text-muted-foreground">{node.role}</span>
          <NodeIngressBadge status={node.ingressStatus} />
          <NodeDrainBadge node={node} />
        </div>
        <p className="mt-0.5 pl-4 text-xs text-muted-foreground">
          {describeIngress(node, services)}
        </p>
      </div>
      <ServiceGroups services={services} />
    </section>
  )
}

/** A node on the canvas. It reports its height, which the lines and the default layout need. */
function CanvasCard({
  node,
  services,
  position,
  linked,
  onHeight,
}: {
  node: ClusterNode
  services: ProjectService[]
  position: Point
  linked: boolean
  onHeight: (id: string, height: number) => void
}) {
  const ref = React.useRef<HTMLDivElement>(null)
  React.useEffect(() => {
    const card = ref.current
    if (!card) return
    const observer = new ResizeObserver(() =>
      onHeight(node.id, card.offsetHeight)
    )
    observer.observe(card)
    return () => observer.disconnect()
  }, [node.id, onHeight])

  return (
    <div
      ref={ref}
      data-node-id={node.id}
      className="absolute top-0 left-0 cursor-grab"
      style={{
        width: CARD_WIDTH,
        transform: `translate(${position.x}px, ${position.y}px)`,
      }}
    >
      {linked && (
        <p
          className={cn(
            "absolute bottom-full left-0 pb-1 text-xs whitespace-nowrap",
            node.agentConnected ? "text-muted-foreground" : "text-destructive"
          )}
        >
          {node.agentConnected
            ? `Heartbeat ${node.lastHeartbeat.toLowerCase()}`
            : `Offline, seen ${node.lastHeartbeat.toLowerCase()}`}
        </p>
      )}
      <NodeBox node={node} services={services} />
    </div>
  )
}

// Below this the text on the cards is too small to read, so the first view does not go there.
const READABLE_ZOOM = 0.75
// A press that moves less than this many pixels is a click.
const DRAG_THRESHOLD = 4

function readLayout() {
  try {
    return parseLayout(window.localStorage.getItem(STORAGE_KEYS.NODES_LAYOUT))
  } catch {
    return parseLayout(null)
  }
}

function TopologyCanvas({
  master,
  workers,
  servicesOn,
}: {
  master?: ClusterNode
  workers: ClusterNode[]
  servicesOn: (nodeId: string) => ProjectService[]
}) {
  const canvasRef = React.useRef<HTMLDivElement>(null)
  const [canvas, setCanvas] = React.useState<Size | null>(null)
  const [heights, setHeights] = React.useState<Record<string, number>>({})
  const [layout, setLayout] = React.useState(readLayout)
  // Until someone pans or zooms, the view follows the size of the canvas and the cards.
  const [chosenView, setView] = React.useState<View | null>(null)

  const onHeight = React.useCallback((id: string, height: number) => {
    setHeights((all) => (all[id] === height ? all : { ...all, [id]: height }))
  }, [])

  React.useEffect(() => {
    const el = canvasRef.current
    if (!el) return
    const observer = new ResizeObserver(() =>
      setCanvas({ width: el.clientWidth, height: el.clientHeight })
    )
    observer.observe(el)
    return () => observer.disconnect()
  }, [])

  const nodes = master ? [master, ...workers] : workers
  const shape = canvas && canvas.width < 640 ? "narrow" : "wide"
  const moved = layout[shape]
  const positions = {
    ...defaultPositions(
      master?.id,
      workers.map((w) => w.id),
      heights,
      shape === "narrow"
    ),
    ...moved,
  }
  const cardOf = (id: string) => ({
    ...positions[id],
    width: CARD_WIDTH,
    height: heights[id] ?? 0,
  })
  const cards = nodes.map((n) => cardOf(n.id))
  const ready = canvas !== null && nodes.every((n) => heights[n.id])
  const autoView = fitView(
    cards,
    canvas ?? { width: 0, height: 0 },
    READABLE_ZOOM
  )
  const view = chosenView ?? autoView
  const changeView = (change: (view: View) => View) =>
    setView((current) => change(current ?? autoView))

  const saveLayout = (next: typeof layout) => {
    setLayout(next)
    try {
      window.localStorage.setItem(
        STORAGE_KEYS.NODES_LAYOUT,
        JSON.stringify(next)
      )
    } catch {
      // Storage is blocked or full: the layout lasts until the page is left.
    }
  }

  const zoomBy = (factor: number) =>
    canvas &&
    changeView((v) =>
      zoomAt(v, { x: canvas.width / 2, y: canvas.height / 2 }, factor)
    )

  // Not a React handler: those are passive for wheel events and cannot stop the page scrolling.
  const onWheel = React.useEffectEvent((e: WheelEvent) => {
    e.preventDefault()
    const box = canvasRef.current!.getBoundingClientRect()
    const delta = e.deltaMode === WheelEvent.DOM_DELTA_LINE ? 16 : 1
    // A trackpad pinch arrives as a wheel event with ctrlKey and small steps.
    const speed = e.ctrlKey ? 0.01 : 0.0015
    changeView((v) =>
      zoomAt(
        v,
        { x: e.clientX - box.left, y: e.clientY - box.top },
        Math.exp(-e.deltaY * delta * speed)
      )
    )
  })
  React.useEffect(() => {
    const el = canvasRef.current
    if (!el) return
    const listener = (e: WheelEvent) => onWheel(e)
    el.addEventListener("wheel", listener, { passive: false })
    return () => el.removeEventListener("wheel", listener)
  }, [])

  const pointers = React.useRef(new Map<number, Point>())
  const gesture = React.useRef<{
    nodeId?: string
    origin: Point
    start: Point
    dragging: boolean
  } | null>(null)

  const onPointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return
    const at = { x: e.clientX, y: e.clientY }
    if (e.isPrimary) pointers.current.clear()
    pointers.current.set(e.pointerId, at)
    if (pointers.current.size > 1) {
      // A second finger turns the drag into a pinch.
      gesture.current = { origin: view, start: at, dragging: true }
      for (const id of pointers.current.keys()) {
        e.currentTarget.setPointerCapture(id)
      }
      return
    }
    const nodeId = (e.target as Element).closest<HTMLElement>("[data-node-id]")
      ?.dataset.nodeId
    gesture.current = {
      nodeId,
      origin: nodeId ? positions[nodeId] : view,
      start: at,
      dragging: false,
    }
  }

  const onPointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const last = pointers.current.get(e.pointerId)
    const drag = gesture.current
    if (!last || !drag) return
    const at = { x: e.clientX, y: e.clientY }

    const other = [...pointers.current].find(([id]) => id !== e.pointerId)?.[1]
    if (other) {
      pointers.current.set(e.pointerId, at)
      const box = e.currentTarget.getBoundingClientRect()
      const before = Math.hypot(last.x - other.x, last.y - other.y)
      const after = Math.hypot(at.x - other.x, at.y - other.y)
      changeView((v) =>
        zoomAt(
          {
            ...v,
            x: v.x + (at.x - last.x) / 2,
            y: v.y + (at.y - last.y) / 2,
          },
          {
            x: (at.x + other.x) / 2 - box.left,
            y: (at.y + other.y) / 2 - box.top,
          },
          before > 0 ? after / before : 1
        )
      )
      return
    }

    if (!drag.dragging) {
      const distance = Math.hypot(at.x - drag.start.x, at.y - drag.start.y)
      if (distance < DRAG_THRESHOLD) return
      drag.dragging = true
      e.currentTarget.setPointerCapture(e.pointerId)
    }
    pointers.current.set(e.pointerId, at)
    if (drag.nodeId) {
      setView(view) // the canvas must not refit under the card
      saveLayout({
        ...layout,
        [shape]: {
          ...moved,
          [drag.nodeId]: {
            x: drag.origin.x + (at.x - drag.start.x) / view.zoom,
            y: drag.origin.y + (at.y - drag.start.y) / view.zoom,
          },
        },
      })
    } else {
      changeView((v) => ({
        ...v,
        x: v.x + at.x - last.x,
        y: v.y + at.y - last.y,
      }))
    }
  }

  const onPointerEnd = (e: React.PointerEvent<HTMLDivElement>) => {
    pointers.current.delete(e.pointerId)
  }

  return (
    <div className="border border-border bg-card">
      <div className="flex items-center justify-end gap-1 border-b border-border p-1.5">
        <Button
          variant="ghost"
          size="sm"
          className="mr-auto text-xs"
          disabled={chosenView === null && Object.keys(moved).length === 0}
          onClick={() => {
            saveLayout({ ...layout, [shape]: {} })
            setView(null)
          }}
        >
          Reset layout
        </Button>
        <Button
          variant="ghost"
          size="icon"
          aria-label="Zoom out"
          onClick={() => zoomBy(1 / 1.25)}
        >
          <MinusIcon className="size-4" />
        </Button>
        <span className="w-10 text-center text-xs text-muted-foreground tabular-nums">
          {Math.round(view.zoom * 100)}%
        </span>
        <Button
          variant="ghost"
          size="icon"
          aria-label="Zoom in"
          onClick={() => zoomBy(1.25)}
        >
          <PlusIcon className="size-4" />
        </Button>
        <Button
          variant="ghost"
          size="icon"
          aria-label="Fit to screen"
          title="Fit to screen"
          onClick={() => canvas && setView(fitView(cards, canvas))}
        >
          <ArrowsOutIcon className="size-4" />
        </Button>
      </div>
      <div
        ref={canvasRef}
        data-testid="topology-canvas"
        className="relative h-[58dvh] min-h-96 cursor-grab touch-none overflow-clip bg-background select-none active:cursor-grabbing"
        style={{
          backgroundImage:
            "radial-gradient(var(--border) 1px, transparent 1px)",
          backgroundSize: `${24 * view.zoom}px ${24 * view.zoom}px`,
          backgroundPosition: `${view.x}px ${view.y}px`,
        }}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerEnd}
        onPointerCancel={onPointerEnd}
        // A card is dragged by its links too: not as a link, and without following it.
        onDragStart={(e) => e.preventDefault()}
        onClickCapture={(e) => {
          if (e.detail > 0 && gesture.current?.dragging) {
            e.preventDefault()
            e.stopPropagation()
          }
        }}
        onFocus={(e) => {
          if (!e.target.matches(":focus-visible")) return
          // The canvas does not scroll, so bring what the keyboard reached into view.
          const box = e.currentTarget.getBoundingClientRect()
          const item = e.target.getBoundingClientRect()
          const shift = (from: number, to: number, min: number, max: number) =>
            from < min ? min - from + 16 : to > max ? max - to - 16 : 0
          const x = shift(item.left, item.right, box.left, box.right)
          const y = shift(item.top, item.bottom, box.top, box.bottom)
          if (x || y) changeView((v) => ({ ...v, x: v.x + x, y: v.y + y }))
        }}
      >
        <div
          className={cn("absolute top-0 left-0", !ready && "invisible")}
          style={{
            transform: `translate(${view.x}px, ${view.y}px) scale(${view.zoom})`,
            transformOrigin: "0 0",
          }}
        >
          {master && (
            <svg
              aria-hidden="true"
              className="pointer-events-none absolute top-0 left-0 size-px overflow-visible"
              fill="none"
              strokeWidth={2}
            >
              {workers.map((worker) => {
                const d = linkPath(cardOf(master.id), cardOf(worker.id))
                const length = linkLength(d)
                return worker.agentConnected ? (
                  <g key={worker.id}>
                    <path d={d} className="stroke-muted-foreground/50" />
                    <path
                      d={d}
                      strokeWidth={4}
                      style={
                        {
                          "--length": `${length}px`,
                          animationDuration: `${length / HEARTBEAT_SPEED}s`,
                        } as React.CSSProperties
                      }
                      className="tk-heartbeat stroke-emerald-500 motion-reduce:hidden"
                    />
                  </g>
                ) : (
                  <path
                    key={worker.id}
                    d={d}
                    strokeDasharray="6 6"
                    className="stroke-destructive"
                  />
                )
              })}
            </svg>
          )}
          {nodes.map((node) => (
            <CanvasCard
              key={node.id}
              node={node}
              services={servicesOn(node.id)}
              position={positions[node.id]}
              linked={node !== master}
              onHeight={onHeight}
            />
          ))}
        </div>
      </div>
    </div>
  )
}

/** nodes decides which workers are listed; the master is always there. */
export function NodeTopology({
  master,
  nodes,
  allNodeIds,
}: {
  master?: ClusterNode
  nodes: ClusterNode[]
  allNodeIds: string[]
}) {
  const { services } = usePlatformData()
  const workers = nodes
    .filter((n) => n.role !== NODE_ROLE.MASTER)
    .sort((a, b) => a.name.localeCompare(b.name))
  const homeless = services.filter((s) => !allNodeIds.includes(s.targetNodeId))

  return (
    <div className="space-y-6">
      <TopologyCanvas
        master={master}
        workers={workers}
        servicesOn={(id) => services.filter((s) => s.targetNodeId === id)}
      />
      {homeless.length > 0 && (
        <section
          aria-label="Services without a node"
          className="border border-border bg-card"
        >
          <h2 className="border-b border-border px-3 py-2.5 text-sm font-medium">
            Without a node
          </h2>
          <ServiceGroups services={homeless} />
        </section>
      )}
    </div>
  )
}

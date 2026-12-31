"use client"

import * as React from "react"
import { DotsSixVerticalIcon } from "@phosphor-icons/react"
import { motion, useReducedMotion } from "motion/react"

import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"

/** How long the arrow keys rest before the order counts as chosen. */
const SETTLE_MS = 800

/** So close to an edge, in pixels, a drag scrolls the page. */
const EDGE = 56

/** The list with one item in another place. Past an end, it stays at that end. */
export function moveItem(ids: string[], id: string, to: number): string[] {
  const rest = ids.filter((x) => x !== id)
  rest.splice(Math.max(to, 0), 0, id)
  return rest
}

/** Where a pointer at `y` drops an item, among the heights of the others from the top. */
export function dropIndex(heights: number[], y: number): number {
  let top = 0
  const at = heights.findIndex((height) => {
    top += height
    return y < top - height / 2
  })
  return at < 0 ? heights.length : at
}

function scrollerOf(element: HTMLElement): Element {
  for (let up = element.parentElement; up; up = up.parentElement) {
    if (
      up.scrollHeight > up.clientHeight &&
      /auto|scroll/.test(getComputedStyle(up).overflowY)
    ) {
      return up
    }
  }
  return document.documentElement
}

interface Move {
  from: string[]
  to: string[]
}

const GroupContext = React.createContext<{
  ids: string[]
  disabled: boolean
  dragged?: string
  /** The item that the keyboard moved last. */
  moved?: string
  onKeyDown: (event: React.KeyboardEvent, id: string) => void
  onPointerDown: (event: React.PointerEvent, id: string) => void
  onBlur: () => void
} | null>(null)

const ItemContext = React.createContext<string | null>(null)

function useInside<T>(context: React.Context<T | null>): T {
  const value = React.useContext(context)
  if (value === null)
    throw new Error("Sortable parts belong in a SortableGroup")
  return value
}

/**
 * A list whose items move by their handle: with a pointer, a finger or the
 * arrow keys. It shows the new order at once and reports it when the move ends.
 */
export function SortableGroup({
  as = "ul",
  ids,
  disabled = false,
  onChange,
  className,
  children,
}: {
  as?: "ul" | "tbody"
  ids: string[]
  disabled?: boolean
  /** The new order stays in sight until this is done. `from` is the order at the start. */
  onChange: (to: string[], from: string[]) => Promise<unknown> | void
  className?: string
  children: (id: string, index: number) => React.ReactNode
}) {
  const [move, setMove] = React.useState<Move | null>(null)
  const [isSaving, setIsSaving] = React.useState(false)
  const [moved, setMoved] = React.useState<string>()
  const [dragged, setDragged] = React.useState<string>()
  const list = React.useRef<HTMLElement>(null)
  // A key or the timer can come before the next render.
  const latest = React.useRef<Move | null>(null)
  const timer = React.useRef<number | undefined>(undefined)
  const shown = move?.to ?? ids
  const isLocked = disabled || isSaving

  const show = (to: string[] | null) => {
    latest.current = to && { from: latest.current?.from ?? ids, to }
    setMove(latest.current)
  }
  const stopTimer = () => {
    window.clearTimeout(timer.current)
    timer.current = undefined
  }
  const finish = async () => {
    stopTimer()
    const done = latest.current
    if (!done || isSaving) return
    if (done.to.some((id, i) => id !== done.from[i])) {
      setIsSaving(true)
      try {
        await onChange(done.to, done.from)
      } catch {
        // The caller shows why. The list goes back to its order.
      }
      setIsSaving(false)
    }
    show(null)
  }

  const onKeyDown = (event: React.KeyboardEvent, id: string) => {
    if (event.key === "Escape" && latest.current) {
      event.preventDefault()
      stopTimer()
      show(null)
      return
    }
    if (event.key === "Enter" && latest.current) {
      event.preventDefault()
      void finish()
      return
    }
    const now = latest.current?.to ?? ids
    const at = now.indexOf(id)
    const to = {
      ArrowUp: at - 1,
      ArrowDown: at + 1,
      Home: 0,
      End: now.length,
    }[event.key]
    if (to === undefined) return
    event.preventDefault()
    if (isLocked) return
    setMoved(id)
    show(moveItem(now, id, to))
    stopTimer()
    timer.current = window.setTimeout(() => void finish(), SETTLE_MS)
  }

  const onPointerDown = (event: React.PointerEvent, id: string) => {
    if (isLocked || event.button !== 0 || !event.isPrimary) return
    // The arrow keys were first.
    if (timer.current !== undefined) return void finish()
    const group = list.current!
    const scroller = scrollerOf(group)
    let y = event.clientY
    let frame = 0
    let hasMoved = false

    const place = () => {
      const now = latest.current?.to ?? ids
      const heights = new Map(
        [...group.children].map((row) => [
          (row as HTMLElement).dataset.id,
          (row as HTMLElement).offsetHeight,
        ])
      )
      const others = now.filter((x) => x !== id)
      const to = dropIndex(
        others.map((x) => heights.get(x) ?? 0),
        y - group.getBoundingClientRect().top
      )
      if (to !== now.indexOf(id)) show(moveItem(now, id, to))
    }
    const tick = () => {
      const { top, bottom } = scroller.getBoundingClientRect()
      const above = Math.max(top, 0) + EDGE - y
      const below = y - Math.min(bottom, window.innerHeight) + EDGE
      if (above > 0) scroller.scrollTop -= Math.min(above, EDGE) / 4
      else if (below > 0) scroller.scrollTop += Math.min(below, EDGE) / 4
      place()
      frame = requestAnimationFrame(tick)
    }
    const end = new AbortController()
    const stop = () => {
      end.abort()
      cancelAnimationFrame(frame)
      setDragged(undefined)
    }
    const cancel = () => {
      stop()
      show(null)
    }
    const { signal } = end
    window.addEventListener(
      "pointermove",
      (e) => {
        if (e.pointerId !== event.pointerId) return
        y = e.clientY
        // A click with a shaky hand is no drag.
        if (hasMoved || Math.abs(y - event.clientY) < 4) return
        hasMoved = true
        setDragged(id)
        tick()
      },
      { signal }
    )
    window.addEventListener(
      "pointerup",
      (e) => {
        if (e.pointerId !== event.pointerId) return
        if (hasMoved) place()
        stop()
        void finish()
      },
      { signal }
    )
    window.addEventListener("pointercancel", cancel, { signal })
    window.addEventListener(
      "keydown",
      (e) => {
        // The other keys would move it a second time.
        e.preventDefault()
        e.stopPropagation()
        if (e.key === "Escape") cancel()
      },
      { signal, capture: true }
    )
  }

  const List = as
  return (
    <GroupContext
      value={{
        ids: shown,
        disabled: isLocked,
        dragged,
        moved,
        onKeyDown,
        onPointerDown,
        onBlur: () => {
          if (timer.current !== undefined) void finish()
        },
      }}
    >
      <List
        ref={list as React.Ref<never>}
        className={cn(dragged && "select-none", className)}
      >
        {shown.map(children)}
      </List>
    </GroupContext>
  )
}

export function SortableItem({
  as = "li",
  id,
  className,
  children,
}: {
  as?: "li" | "tr"
  id: string
  className?: string
  children: React.ReactNode
}) {
  const { ids, dragged } = useInside(GroupContext)
  const reducesMotion = useReducedMotion()
  const Item = as === "tr" ? motion.tr : motion.li
  return (
    <ItemContext value={id}>
      <Item
        data-id={id}
        layout={reducesMotion ? false : "position"}
        layoutDependency={ids.join()}
        transition={{ duration: 0.15 }}
        className={cn(className, dragged === id && "bg-muted hover:bg-muted")}
      >
        {children}
      </Item>
    </ItemContext>
  )
}

export function SortableHandle({
  name,
  hint = "Drag, or use the arrow keys",
}: {
  name: string
  hint?: string
}) {
  const { ids, disabled, moved, onKeyDown, onPointerDown, onBlur } =
    useInside(GroupContext)
  const id = useInside(ItemContext)
  return (
    <>
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        className={cn(
          "touch-none text-muted-foreground",
          disabled
            ? "cursor-not-allowed opacity-50"
            : "cursor-grab active:cursor-grabbing"
        )}
        title={hint}
        aria-label={`Move ${name}`}
        // Not `disabled`, which would take the focus away while a move is saved.
        aria-disabled={disabled}
        onPointerDown={(event) => onPointerDown(event, id)}
        onKeyDown={(event) => onKeyDown(event, id)}
        onBlur={onBlur}
      >
        <DotsSixVerticalIcon weight="bold" />
      </Button>
      <span role="status" className="sr-only">
        {moved === id && `Position ${ids.indexOf(id) + 1} of ${ids.length}`}
      </span>
    </>
  )
}

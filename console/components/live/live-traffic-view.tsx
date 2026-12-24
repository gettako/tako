"use client"

import * as React from "react"
import type { Route } from "next"
import Link from "next/link"
import { useSearchParams } from "next/navigation"
import {
  ArrowLeft,
  Maximize2,
  Minimize2,
  Pause,
  PanelRightClose,
  PanelRightOpen,
  Play,
} from "lucide-react"

import { LiveAccessLog } from "@/components/live/live-access-log"
import { LiveTopologyMap } from "@/components/live/live-topology-map"
import { ThemeToggle } from "@/components/theme-toggle"
import {
  useVisitorCountryStatus,
  VisitorCountryToggle,
} from "@/components/live/visitor-country-toggle"
import { Button } from "@/components/ui/button"
import { TakoLogo } from "@/components/ui/tako-logo"
import { usePlatformData } from "@/context/platform-data-context"
import { useSetNodeLocation } from "@/hooks/use-nodes"
import { p95DurationMs, requestsPerSecond } from "@/lib/access-log-stream"
import { cn } from "@/lib/utils"
import { NODE_STATUS, USER_ROLE, type HttpTrafficEvent } from "@/types/platform"

export function LiveTrafficView() {
  const searchParams = useSearchParams()
  const fromParam = searchParams?.get("from")
  const backHref = (fromParam === "nodes" ? "/nodes" : "/monitor") as Route
  const backLabel = fromParam === "nodes" ? "Nodes" : "Monitor"

  const { nodes, currentUser, refresh } = usePlatformData()
  const setNodeLocation = useSetNodeLocation()
  const visitorCountry = useVisitorCountryStatus()
  const canPlaceNodes =
    currentUser.role === USER_ROLE.ADMIN || currentUser.role === USER_ROLE.OWNER
  const [selectedNodeId, setSelectedNodeId] = React.useState<string | null>(
    null
  )
  const [isStreaming, setIsStreaming] = React.useState<boolean>(true)
  const [isFullscreen, setIsFullscreen] = React.useState<boolean>(false)
  const [mobileView, setMobileView] = React.useState<"split" | "map" | "log">(
    "split"
  )
  const [trafficEvents, setTrafficEvents] = React.useState<HttpTrafficEvent[]>(
    []
  )
  const [recentRequests, setRecentRequests] = React.useState<
    HttpTrafficEvent[]
  >([])
  const [now, setNow] = React.useState(() => Date.now())

  // The log can be hidden from tablet width up; the choice is remembered. It stays mounted, since
  // the map and the figures in the header live off its requests.
  const [logOpen, setLogOpen] = React.useState(true)
  React.useEffect(() => {
    if (window.localStorage.getItem("tako.live.logOpen") === "0") {
      setLogOpen(false)
    }
    // A phone starts on the map; the log is one tap away.
    if (window.innerWidth < 768) setMobileView("map")
  }, [])

  // Width of the side panel, draggable and remembered.
  const DEFAULT_LOG_WIDTH = 384
  const MIN_LOG_WIDTH = 280
  const clampLogWidth = (w: number) =>
    Math.round(
      Math.min(
        Math.max(MIN_LOG_WIDTH, w),
        Math.max(MIN_LOG_WIDTH, window.innerWidth * 0.6)
      )
    )
  const [logWidth, setLogWidth] = React.useState(DEFAULT_LOG_WIDTH)
  const [isDraggingSide, setIsDraggingSide] = React.useState(false)
  React.useEffect(() => {
    const saved = Number(window.localStorage.getItem("tako.live.logWidth"))
    if (Number.isFinite(saved) && saved > 0) setLogWidth(clampLogWidth(saved))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])
  const saveLogWidth = (w: number) => {
    setLogWidth(w)
    window.localStorage.setItem("tako.live.logWidth", String(w))
  }
  const handleSidePointerDown = (e: React.PointerEvent<HTMLButtonElement>) => {
    e.preventDefault()
    const startX = e.clientX
    const startWidth = logWidth
    let latest = startWidth
    setIsDraggingSide(true)
    const onMove = (ev: PointerEvent) => {
      latest = clampLogWidth(startWidth + (startX - ev.clientX))
      setLogWidth(latest)
    }
    const onUp = () => {
      setIsDraggingSide(false)
      saveLogWidth(latest)
      window.removeEventListener("pointermove", onMove)
      window.removeEventListener("pointerup", onUp)
    }
    window.addEventListener("pointermove", onMove)
    window.addEventListener("pointerup", onUp)
  }
  const handleSideKeyDown = (e: React.KeyboardEvent<HTMLButtonElement>) => {
    const step = e.shiftKey ? 80 : 24
    if (e.key === "ArrowLeft") saveLogWidth(clampLogWidth(logWidth + step))
    else if (e.key === "ArrowRight")
      saveLogWidth(clampLogWidth(logWidth - step))
    else return
    e.preventDefault()
  }

  const toggleLog = () =>
    setLogOpen((open) => {
      window.localStorage.setItem("tako.live.logOpen", open ? "0" : "1")
      return !open
    })

  const handleTrafficEvent = React.useCallback((event: HttpTrafficEvent) => {
    setTrafficEvents((prev) => [...prev.slice(-15), event])
  }, [])

  // The window slides with the clock, so the figures fall back to "no
  // traffic" once requests age out.
  React.useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 5000)
    return () => clearInterval(timer)
  }, [])

  const p95Latency = React.useMemo(
    () => p95DurationMs(recentRequests, now),
    [recentRequests, now]
  )
  const liveThroughputRps = React.useMemo(
    () => requestsPerSecond(recentRequests, now),
    [recentRequests, now]
  )

  // Resizable log telemetry height (default 240px on mobile, adjustable via drag)
  const [logHeight, setLogHeight] = React.useState<number>(240)
  const [isDraggingSplitter, setIsDraggingSplitter] =
    React.useState<boolean>(false)
  const splitterDragRef = React.useRef<{
    startY: number
    initialHeight: number
  }>({ startY: 0, initialHeight: 240 })

  const handleSplitterPointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    e.preventDefault()
    splitterDragRef.current = {
      startY: e.clientY,
      initialHeight: logHeight,
    }
    setIsDraggingSplitter(true)

    const onPointerMove = (moveEvent: PointerEvent) => {
      const deltaY = splitterDragRef.current.startY - moveEvent.clientY
      const minHeight = 52 // Peek mode (toolbar only)
      const maxHeight = Math.max(minHeight + 80, window.innerHeight - 140)
      const next = Math.min(
        maxHeight,
        Math.max(minHeight, splitterDragRef.current.initialHeight + deltaY)
      )
      setLogHeight(Math.round(next))
    }

    const onPointerUp = () => {
      setIsDraggingSplitter(false)
      window.removeEventListener("pointermove", onPointerMove)
      window.removeEventListener("pointerup", onPointerUp)
    }

    window.addEventListener("pointermove", onPointerMove)
    window.addEventListener("pointerup", onPointerUp)
  }

  // Double click / tap snaps between presets
  const handleSplitterDoubleClick = () => {
    const minHeight = 52
    const balancedHeight =
      typeof window !== "undefined" && window.innerHeight < 700 ? 200 : 250
    const expandedHeight =
      typeof window !== "undefined" ? Math.round(window.innerHeight * 0.6) : 380

    setLogHeight((current) => {
      if (current <= minHeight + 20) return balancedHeight
      if (current < expandedHeight - 40) return expandedHeight
      return minHeight
    })
  }

  // Compute cluster health stats from live nodes
  const totalNodes = nodes.length
  const onlineNodes = nodes.filter(
    (n) => n.status === NODE_STATUS.ONLINE
  ).length
  const offlineNodes = nodes.filter(
    (n) => n.status === NODE_STATUS.OFFLINE
  ).length

  // Esc leaves fullscreen without going through the button.
  React.useEffect(() => {
    const sync = () => setIsFullscreen(Boolean(document.fullscreenElement))
    document.addEventListener("fullscreenchange", sync)
    return () => document.removeEventListener("fullscreenchange", sync)
  }, [])
  const toggleFullscreen = () => {
    const change = document.fullscreenElement
      ? document.exitFullscreen()
      : document.documentElement.requestFullscreen()
    change.catch(() => {})
  }

  return (
    <div className="flex h-dvh w-full flex-col overflow-hidden bg-background text-foreground select-none">
      {/* Top Header Bar */}
      <header className="z-30 flex h-13 shrink-0 items-center justify-between border-b border-border bg-card/80 px-2.5 sm:h-14 sm:px-4">
        {/* Left: Back Button & Branding */}
        <div className="flex items-center gap-2 sm:gap-3">
          <Link href={backHref}>
            <Button
              size="sm"
              variant="outline"
              className="h-8 gap-1 px-2 text-xs font-medium text-muted-foreground hover:text-foreground sm:px-2.5"
              title={`Back to ${backLabel}`}
              aria-label={`Back to ${backLabel}`}
            >
              <ArrowLeft className="size-3.5" />
              <span className="hidden sm:inline">{backLabel}</span>
            </Button>
          </Link>

          <div className="hidden h-5 w-px bg-border/80 sm:block" />

          <TakoLogo className="size-5.5 shrink-0 sm:size-6" />
          <div className="tk-dotted flex-nowrap! font-mono text-xs whitespace-nowrap text-muted-foreground">
            <span className="inline-flex items-center gap-1.5 text-foreground">
              <span
                className={cn(
                  "size-1.5",
                  isStreaming ? "animate-pulse bg-emerald-500" : "bg-amber-500"
                )}
              />
              {isStreaming ? "Live" : "Paused"}
            </span>
            <span className={cn(offlineNodes > 0 && "text-destructive")}>
              {onlineNodes}/{totalNodes} online
            </span>
            <span
              className="hidden lg:inline"
              title="95th percentile response time over the last 60 seconds"
            >
              P95 {p95Latency === null ? "—" : `${p95Latency} ms`}
            </span>
            <span className="hidden lg:inline">
              {liveThroughputRps === null ? "—" : liveThroughputRps} req/s
            </span>
          </div>
        </div>

        {/* Right: Stream Toggle & Tools */}
        <div className="flex items-center gap-1.5 sm:gap-2">
          <VisitorCountryToggle />

          {/* Log panel toggle; a phone has the view switcher on the map */}
          <Button
            size="sm"
            variant="outline"
            onClick={toggleLog}
            aria-pressed={logOpen}
            title={logOpen ? "Hide the access log" : "Show the access log"}
            aria-label={logOpen ? "Hide the access log" : "Show the access log"}
            className="hidden h-8 gap-1 px-2 text-xs font-medium md:inline-flex"
          >
            {logOpen ? (
              <PanelRightClose className="size-3.5" />
            ) : (
              <PanelRightOpen className="size-3.5" />
            )}
            <span>Log</span>
          </Button>

          {/* Stream Play/Pause Toggle */}
          <Button
            size="sm"
            variant="outline"
            onClick={() => setIsStreaming((prev) => !prev)}
            className="h-8 gap-1 px-2 text-xs font-medium text-foreground hover:bg-muted sm:px-2.5"
            title={isStreaming ? "Pause live updates" : "Resume live updates"}
          >
            {isStreaming ? (
              <>
                <Pause className="size-3.5 text-amber-500" />
                <span className="hidden sm:inline">Pause</span>
              </>
            ) : (
              <>
                <Play className="size-3.5 text-emerald-500" />
                <span className="hidden sm:inline">Resume</span>
              </>
            )}
          </Button>

          {/* Fullscreen Toggle (Desktop / Tablet) */}
          <Button
            size="icon-xs"
            variant="ghost"
            onClick={toggleFullscreen}
            className="hidden size-8 sm:inline-flex"
            title={isFullscreen ? "Exit full screen" : "Full screen"}
            aria-label={isFullscreen ? "Exit full screen" : "Full screen"}
          >
            {isFullscreen ? (
              <Minimize2 className="size-4" />
            ) : (
              <Maximize2 className="size-4" />
            )}
          </Button>

          {/* Theme Toggle */}
          <ThemeToggle />
        </div>
      </header>

      {/* Main Content: Split View (Map Top, Telemetry Bottom) */}
      <main className="flex flex-1 flex-col gap-1.5 overflow-hidden p-1.5 sm:gap-3 sm:p-3 md:gap-4 md:p-4 xl:flex-row">
        {/* Live Topology Map */}
        <div
          className={cn(
            "min-h-0",
            mobileView === "log" ? "hidden md:flex md:flex-1" : "flex flex-1"
          )}
        >
          <LiveTopologyMap
            nodes={nodes}
            selectedNodeId={selectedNodeId}
            onSelectNode={setSelectedNodeId}
            isStreaming={isStreaming}
            mobileView={mobileView}
            onMobileViewChange={setMobileView}

            trafficEvents={trafficEvents}
            attribution={
              visitorCountry.data?.enabled
                ? visitorCountry.data.attribution
                : undefined
            }
            onPlaceNode={
              canPlaceNodes
                ? async (id, position) => {
                    await setNodeLocation.mutateAsync({
                      id,
                      city: nodes.find((n) => n.id === id)?.location.city,
                      ...position,
                    })
                    await refresh()
                  }
                : undefined
            }
          />
        </div>

        {/* Side panel width handle (wide screens) */}
        {logOpen && (
          <button
            type="button"
            aria-label="Resize the access log"
            onPointerDown={handleSidePointerDown}
            onKeyDown={handleSideKeyDown}
            onDoubleClick={() => saveLogWidth(DEFAULT_LOG_WIDTH)}
            title="Drag to resize the log (double click to reset)"
            className="group -mx-2 hidden w-4 shrink-0 cursor-col-resize touch-none items-center justify-center select-none focus-visible:outline-none xl:flex"
          >
            <div
              className={cn(
                "h-10 w-1 transition-all duration-120 group-focus-visible:bg-foreground",
                isDraggingSide
                  ? "h-14 bg-foreground"
                  : "bg-muted-foreground/35 group-hover:h-14 group-hover:bg-muted-foreground/70"
              )}
            />
          </button>
        )}

        {/* Resizable Divider Handle (in split view) */}
        {mobileView === "split" && (
          <div
            onPointerDown={handleSplitterPointerDown}
            onDoubleClick={handleSplitterDoubleClick}
            className={cn(
              "group relative z-30 flex h-3.5 w-full shrink-0 cursor-row-resize touch-none items-center justify-center py-0.5 select-none xl:hidden",
              isDraggingSplitter && "cursor-row-resize",
              !logOpen && "md:hidden"
            )}
            title="Drag to resize the log (double click to snap)"
            aria-label="Drag to resize the log"
          >
            {/* Tactile drag pill */}
            <div
              className={cn(
                "rounded-full transition-all duration-120",
                isDraggingSplitter
                  ? "h-1.5 w-16 bg-foreground"
                  : "h-1 w-10 bg-muted-foreground/35 group-hover:w-14 group-hover:bg-muted-foreground/70"
              )}
            />
          </div>
        )}

        {/* Live Telemetry Stream Log */}
        <div
          style={
            {
              "--log-w": `${logWidth}px`,
              ...(mobileView === "split"
                ? { "--log-h": `${logHeight}px` }
                : {}),
            } as React.CSSProperties
          }
          className={cn(
            logOpen
              ? "xl:flex! xl:h-auto! xl:w-(--log-w) xl:flex-none! xl:overflow-hidden"
              : "md:hidden!",
            mobileView === "map"
              ? "hidden md:block md:h-72 md:shrink-0 lg:h-80"
              : mobileView === "log"
                ? "flex flex-1 overflow-hidden md:h-72 md:shrink-0 lg:h-80"
                : "h-(--log-h) shrink-0 overflow-hidden"
          )}
        >
          <LiveAccessLog
            nodes={nodes}
            isStreaming={isStreaming}
            selectedNodeId={selectedNodeId}
            onSelectNode={setSelectedNodeId}
            mobileView={mobileView}
            onMobileViewChange={setMobileView}
            onTrafficEvent={handleTrafficEvent}
            onEventsChange={setRecentRequests}
          />
        </div>
      </main>
    </div>
  )
}

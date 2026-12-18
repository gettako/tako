"use client"

import * as React from "react"
import type { Route } from "next"
import Link from "next/link"
import { useSearchParams } from "next/navigation"
import {
  AlertTriangle,
  ArrowLeft,
  CheckCircle2,
  Gauge,
  Layers,
  Maximize2,
  Minimize2,
  Pause,
  PanelRightClose,
  PanelRightOpen,
  Play,
  Tv,
  Zap,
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
import {
  NODE_ROLE,
  NODE_STATUS,
  SERVICE_STATUS,
  USER_ROLE,
  type HttpTrafficEvent,
} from "@/types/platform"

export function LiveTrafficView() {
  const searchParams = useSearchParams()
  const fromParam = searchParams?.get("from")
  const backHref = (fromParam === "nodes" ? "/nodes" : "/monitor") as Route
  const backLabel = fromParam === "nodes" ? "Nodes" : "Monitor"

  const { nodes, services, currentUser, refresh } = usePlatformData()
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
  const [isNocMode, setIsNocMode] = React.useState<boolean>(false)

  // On wide screens the log is a side panel an admin can hide; the choice is
  // remembered. Below that width it stays under the map as before.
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
  const runningServicesCount = services.filter(
    (s) => s.status === SERVICE_STATUS.RUNNING
  ).length

  // Fullscreen toggle handler
  const handleToggleFullscreen = () => {
    if (!document.fullscreenElement) {
      document.documentElement.requestFullscreen().catch(() => {})
      setIsFullscreen(true)
    } else {
      if (document.exitFullscreen) {
        document.exitFullscreen().catch(() => {})
        setIsFullscreen(false)
      }
    }
  }

  return (
    <div className="flex h-dvh w-full flex-col overflow-hidden bg-background text-foreground select-none">
      {/* Top Header Bar */}
      <header className="z-30 flex h-13 shrink-0 items-center justify-between border-b border-border bg-card/80 px-2.5 backdrop-blur-md sm:h-14 sm:px-4">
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

          <div className="flex items-center gap-1.5 sm:gap-2">
            <TakoLogo className="size-5.5 shrink-0 sm:size-6" />
            <div className="flex flex-col">
              <div className="flex items-center gap-1">
                <span className="text-[11px] font-bold tracking-tight text-foreground uppercase sm:text-xs">
                  Live
                </span>
                <span className="flex size-1.5 animate-pulse rounded-full bg-emerald-500" />
              </div>
              <span className="hidden font-mono text-[9.5px] text-muted-foreground xl:inline">
                Nodes and ingress traffic
              </span>
            </div>
          </div>
        </div>

        {/* Center: Cluster Telemetry Badges (Desktop) */}
        <div className="hidden items-center gap-2 font-mono text-xs whitespace-nowrap lg:flex">
          {/* Nodes Online Ratio */}
          <div
            className={cn(
              "flex items-center gap-1.5 rounded-md border px-2.5 py-1 text-xs shadow-2xs",
              offlineNodes > 0
                ? "border-red-500/40 bg-red-950/30 text-red-300"
                : "border-border/80 bg-muted/30 text-foreground"
            )}
          >
            {offlineNodes > 0 ? (
              <AlertTriangle className="size-3 text-red-500" />
            ) : (
              <CheckCircle2 className="size-3 text-emerald-500" />
            )}
            <span className="text-muted-foreground">Cluster Nodes:</span>
            <span className="font-bold">
              {onlineNodes}/{totalNodes} Online
            </span>
          </div>

          {/* P95 Latency */}
          <div className="flex items-center gap-1.5 rounded-md border border-border/80 bg-muted/30 px-2.5 py-1 text-xs">
            <Gauge className="size-3 text-emerald-500" />
            <span
              className="text-muted-foreground"
              title="95th percentile response time over the last 60 seconds"
            >
              P95:
            </span>
            <span className="font-semibold text-foreground">
              {p95Latency === null ? "—" : `${p95Latency} ms`}
            </span>
          </div>

          {/* Edge Throughput */}
          <div className="flex items-center gap-1.5 rounded-md border border-border/80 bg-muted/30 px-2.5 py-1 text-xs">
            <Zap className="size-3 text-amber-500" />
            <span className="text-muted-foreground">Throughput:</span>
            <span className="font-semibold text-foreground">
              {liveThroughputRps === null ? "—" : `${liveThroughputRps} req/s`}
            </span>
          </div>

          {/* Active Workloads */}
          <div className="flex items-center gap-1.5 rounded-md border border-border/80 bg-muted/30 px-2.5 py-1 text-xs">
            <Layers className="size-3 text-primary" />
            <span className="text-muted-foreground">Services:</span>
            <span className="font-semibold text-foreground">
              {runningServicesCount > 0
                ? `${runningServicesCount} Active`
                : `${services.length} Total`}
            </span>
          </div>
        </div>

        {/* Right: Stream Toggle & Tools */}
        <div className="flex items-center gap-1.5 sm:gap-2">
          {/* NOC Mode Wallboard Toggle */}
          <Button
            size="sm"
            variant={isNocMode ? "secondary" : "outline"}
            onClick={() => setIsNocMode((prev) => !prev)}
            className={cn(
              "h-8 gap-1 px-2 text-xs font-medium sm:px-2.5",
              isNocMode
                ? "border-primary/50 bg-primary/10 font-semibold text-primary"
                : "text-foreground hover:bg-muted"
            )}
            title={
              isNocMode
                ? "Exit NOC View (Restore Split Telemetry)"
                : "NOC Wallboard View (Full Topology Map)"
            }
          >
            <Tv className="size-3.5" />
            <span className="hidden md:inline">NOC View</span>
          </Button>

          <VisitorCountryToggle />

          {/* Log panel toggle (side panel, wide screens) */}
          <Button
            size="sm"
            variant="outline"
            onClick={toggleLog}
            aria-pressed={logOpen}
            title={logOpen ? "Hide the access log" : "Show the access log"}
            aria-label={logOpen ? "Hide the access log" : "Show the access log"}
            className="hidden h-8 gap-1 px-2 text-xs font-medium xl:inline-flex"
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
            title={
              isStreaming
                ? "Pause real-time telemetry stream"
                : "Resume real-time telemetry stream"
            }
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
            onClick={handleToggleFullscreen}
            className="hidden size-8 sm:inline-flex"
            title={isFullscreen ? "Exit Fullscreen" : "Enter Fullscreen"}
            aria-label="Toggle Fullscreen"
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

      {/* Main Content: Split View (Map Top, Telemetry Bottom, with Mobile Adaptability & NOC Mode) */}
      <main className="flex flex-1 flex-col gap-1.5 overflow-hidden p-1.5 sm:gap-3 sm:p-3 md:gap-4 md:p-4 xl:flex-row">
        {/* Live Topology Map */}
        <div
          className={cn(
            "min-h-0",
            isNocMode
              ? "flex flex-1"
              : mobileView === "log"
                ? "hidden md:flex md:flex-1"
                : "flex flex-1"
          )}
        >
          <LiveTopologyMap
            nodes={nodes}
            selectedNodeId={selectedNodeId}
            onSelectNode={setSelectedNodeId}
            isStreaming={isStreaming}
            mobileView={mobileView}
            onMobileViewChange={setMobileView}
            onlineNodes={onlineNodes}
            totalNodes={totalNodes}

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
        {!isNocMode && logOpen && (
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
                "h-10 w-1 rounded-full transition-all duration-150 group-focus-visible:bg-primary",
                isDraggingSide
                  ? "h-14 bg-primary"
                  : "bg-muted-foreground/35 group-hover:h-14 group-hover:bg-muted-foreground/70"
              )}
            />
          </button>
        )}

        {/* Resizable Divider Handle (in split view, hidden in NOC mode) */}
        {!isNocMode && mobileView === "split" && (
          <div
            onPointerDown={handleSplitterPointerDown}
            onDoubleClick={handleSplitterDoubleClick}
            className={cn(
              "group relative z-30 flex h-3.5 w-full shrink-0 cursor-row-resize touch-none items-center justify-center py-0.5 select-none xl:hidden",
              isDraggingSplitter && "cursor-row-resize"
            )}
            title="Drag to resize telemetry log height (double click to snap)"
            aria-label="Drag to resize telemetry log height"
          >
            {/* Tactile drag pill */}
            <div
              className={cn(
                "rounded-full transition-all duration-150",
                isDraggingSplitter
                  ? "h-1.5 w-16 bg-primary shadow-xs"
                  : "h-1 w-10 bg-muted-foreground/35 group-hover:w-14 group-hover:bg-muted-foreground/70"
              )}
            />
          </div>
        )}

        {/* Live Telemetry Stream Log (hidden in NOC mode) */}
        {!isNocMode && (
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
                : "xl:hidden!",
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
              onToggleStreaming={() => setIsStreaming((prev) => !prev)}
              selectedNodeId={selectedNodeId}
              onSelectNode={setSelectedNodeId}
              mobileView={mobileView}
              onMobileViewChange={setMobileView}
              onTrafficEvent={handleTrafficEvent}
              onEventsChange={setRecentRequests}
            />
          </div>
        )}
      </main>
    </div>
  )
}

"use client"

import * as React from "react"
import type { Route } from "next"
import Link from "next/link"
import { useSearchParams } from "next/navigation"
import {
  ArrowLeftIcon,
  ArrowsInIcon,
  ArrowsOutIcon,
  PauseIcon,
  PlayIcon,
  SquareHalfBottomIcon,
  WarningCircleIcon,
} from "@phosphor-icons/react"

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
import { useDomainConfig, useTraefikAccessLog } from "@/hooks/use-domain"
import { useSetNodeLocation } from "@/hooks/use-nodes"
import {
  p95DurationMs,
  pickForMap,
  requestsPerSecond,
} from "@/lib/access-log-stream"
import { isInternalTraffic } from "@/lib/node-geo"
import { cn } from "@/lib/utils"
import { NODE_STATUS, USER_ROLE, type HttpTrafficEvent } from "@/types/platform"

const DEFAULT_LOG_HEIGHT = 208
/** Only the header of the log. */
const MIN_LOG_HEIGHT = 52

function clampLogHeight(height: number) {
  const max = Math.max(MIN_LOG_HEIGHT + 80, window.innerHeight - 240)
  return Math.round(Math.min(max, Math.max(MIN_LOG_HEIGHT, height)))
}

export function LiveTrafficView() {
  const searchParams = useSearchParams()
  const fromParam = searchParams?.get("from")
  const backHref = (fromParam === "nodes" ? "/nodes" : "/monitor") as Route
  const backLabel = fromParam === "nodes" ? "Nodes" : "Monitor"

  const { nodes, currentUser, refresh } = usePlatformData()
  const setNodeLocation = useSetNodeLocation()
  const visitorCountry = useVisitorCountryStatus()
  const { data: domainConfig } = useDomainConfig()
  const accessLog = useTraefikAccessLog()
  const consoleHosts = React.useMemo(
    () => [
      typeof window === "undefined" ? "" : window.location.host,
      domainConfig?.domain ?? "",
    ],
    [domainConfig?.domain]
  )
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

  // Height of the log, draggable and remembered.
  const [logHeight, setLogHeight] = React.useState(DEFAULT_LOG_HEIGHT)
  const [isResizing, setIsResizing] = React.useState(false)
  React.useEffect(() => {
    const saved = Number(window.localStorage.getItem("tako.live.logHeight"))
    if (saved > 0) setLogHeight(clampLogHeight(saved))
  }, [])
  const saveLogHeight = (height: number) => {
    setLogHeight(height)
    window.localStorage.setItem("tako.live.logHeight", String(height))
  }
  const handleResizeStart = (e: React.PointerEvent<HTMLButtonElement>) => {
    const handle = e.currentTarget
    const startY = e.clientY
    let latest = logHeight
    handle.setPointerCapture(e.pointerId)
    setIsResizing(true)
    const onMove = (ev: PointerEvent) => {
      latest = clampLogHeight(logHeight + startY - ev.clientY)
      setLogHeight(latest)
    }
    const onEnd = () => {
      setIsResizing(false)
      saveLogHeight(latest)
      handle.removeEventListener("pointermove", onMove)
      handle.removeEventListener("lostpointercapture", onEnd)
    }
    handle.addEventListener("pointermove", onMove)
    handle.addEventListener("lostpointercapture", onEnd)
  }
  const handleResizeKey = (e: React.KeyboardEvent<HTMLButtonElement>) => {
    const step = e.shiftKey ? 80 : 24
    if (e.key === "ArrowUp") saveLogHeight(clampLogHeight(logHeight + step))
    else if (e.key === "ArrowDown")
      saveLogHeight(clampLogHeight(logHeight - step))
    else return
    e.preventDefault()
  }

  const toggleLog = () =>
    setLogOpen((open) => {
      window.localStorage.setItem("tako.live.logOpen", open ? "0" : "1")
      return !open
    })

  const handleTraffic = React.useCallback(
    (events: HttpTrafficEvent[]) => {
      const visitors = events.filter(
        (ev) => !isInternalTraffic(ev, consoleHosts)
      )
      setTrafficEvents((prev) => [...prev, ...pickForMap(visitors)].slice(-16))
    },
    [consoleHosts]
  )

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
    <div className="flex h-dvh w-full flex-col overflow-hidden bg-[var(--tk-page)] text-foreground select-none">
      {/* Top Header Bar */}
      <header className="z-30 flex h-13 shrink-0 items-center justify-between border-b border-border bg-card/80 px-2.5 sm:h-14 sm:px-4">
        {/* Left: Back Button & Branding */}
        <div className="flex items-center gap-2 sm:gap-3">
          <Link href={backHref}>
            <Button
              size="sm"
              variant="outline"
              className="text-muted-foreground hover:text-foreground"
              title={`Back to ${backLabel}`}
              aria-label={`Back to ${backLabel}`}
            >
              <ArrowLeftIcon className="size-3.5" />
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
            className="hidden md:inline-flex"
          >
            {logOpen ? (
              <SquareHalfBottomIcon className="size-3.5" />
            ) : (
              <SquareHalfBottomIcon className="size-3.5" />
            )}
            <span>Log</span>
          </Button>

          {/* Stream Play/Pause Toggle */}
          <Button
            size="sm"
            variant="outline"
            onClick={() => setIsStreaming((prev) => !prev)}
            className="text-foreground hover:bg-muted"
            title={isStreaming ? "Pause live updates" : "Resume live updates"}
          >
            {isStreaming ? (
              <>
                <PauseIcon className="size-3.5 text-amber-500" />
                <span className="hidden sm:inline">Pause</span>
              </>
            ) : (
              <>
                <PlayIcon className="size-3.5 text-emerald-500" />
                <span className="hidden sm:inline">Resume</span>
              </>
            )}
          </Button>

          {/* Fullscreen Toggle (Desktop / Tablet) */}
          <Button
            size="icon-sm"
            variant="ghost"
            onClick={toggleFullscreen}
            className="hidden sm:inline-flex"
            title={isFullscreen ? "Exit full screen" : "Full screen"}
            aria-label={isFullscreen ? "Exit full screen" : "Full screen"}
          >
            {isFullscreen ? (
              <ArrowsInIcon className="size-4" />
            ) : (
              <ArrowsOutIcon className="size-4" />
            )}
          </Button>

          {/* Theme Toggle */}
          <ThemeToggle />
        </div>
      </header>

      {accessLog.data?.enabled === false && (
        <output className="flex shrink-0 flex-wrap items-center gap-x-2 gap-y-1 border-b border-border bg-amber-500/10 px-4 py-2 text-xs text-amber-600 dark:text-amber-400">
          <WarningCircleIcon className="size-3.5 shrink-0" />
          <span>
            The Traefik access log is off, so this page shows no traffic.
          </span>
          <Link
            href="/settings"
            className="font-medium underline underline-offset-4"
          >
            Turn it on in Settings
          </Link>
        </output>
      )}

      {/* The map takes the height that the log below it leaves. */}
      <main className="flex min-h-0 flex-1 flex-col gap-3 overflow-hidden p-1.5 sm:p-3 md:gap-4 md:p-4">
        <div
          className={cn(
            "flex min-h-0 flex-1",
            mobileView === "log" && "max-md:hidden"
          )}
        >
          <LiveTopologyMap
            nodes={nodes}
            consoleHosts={consoleHosts}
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

        <button
          type="button"
          aria-label="Resize the access log"
          title="Drag to resize the log, double click to reset"
          onPointerDown={handleResizeStart}
          onKeyDown={handleResizeKey}
          onDoubleClick={() => saveLogHeight(DEFAULT_LOG_HEIGHT)}
          className={cn(
            "group relative z-30 -my-3 flex h-3 shrink-0 cursor-row-resize touch-none items-center justify-center select-none after:absolute after:inset-x-0 after:-inset-y-1 focus-visible:outline-none md:-my-4 md:h-4",
            mobileView !== "split" && "max-md:hidden",
            !logOpen && "md:hidden"
          )}
        >
          <span
            className={cn(
              "h-1 w-10 rounded-full transition-colors duration-120 group-focus-visible:bg-foreground",
              isResizing
                ? "bg-foreground"
                : "bg-muted-foreground/35 group-hover:bg-muted-foreground/70"
            )}
          />
        </button>

        <div
          style={{ "--log-h": `${logHeight}px` } as React.CSSProperties}
          className={cn(
            "h-(--log-h) shrink-0",
            mobileView === "map" && "max-md:hidden",
            mobileView === "log" &&
              "max-md:h-auto max-md:min-h-0 max-md:flex-1",
            !logOpen && "md:hidden"
          )}
        >
          <LiveAccessLog
            nodes={nodes}
            consoleHosts={consoleHosts}
            isStreaming={isStreaming}
            selectedNodeId={selectedNodeId}
            onSelectNode={setSelectedNodeId}
            mobileView={mobileView}
            onMobileViewChange={setMobileView}
            onTraffic={handleTraffic}
            onEventsChange={setRecentRequests}
          />
        </div>
      </main>
    </div>
  )
}

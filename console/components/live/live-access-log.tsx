"use client"

import * as React from "react"
import { Popover } from "@base-ui/react/popover"
import {
  DotsThreeIcon,
  DownloadSimpleIcon,
  FunnelSimpleIcon,
  MagnifyingGlassIcon,
  TrashIcon,
  XIcon,
} from "@phosphor-icons/react"

import { Segmented } from "@/components/settings/update-dialog-parts"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { takeNewEvents } from "@/lib/access-log-stream"
import { failureMessage } from "@/lib/failure"
import { isInternalTraffic } from "@/lib/node-geo"
import { cn } from "@/lib/utils"
import { getAccessLogs } from "@/services/monitoring.service"
import { ClusterNode, type HttpTrafficEvent } from "@/types/platform"

const POLL_INTERVAL_MS = 3000
const BUFFER_SIZE = 250
const STATUSES = ["all", "2xx", "3xx", "4xx", "5xx"].map((id) => ({
  id,
  label: id === "all" ? "All" : id,
}))
const METHODS = ["all", "GET", "POST", "PUT", "DELETE"].map((id) => ({
  id,
  label: id === "all" ? "All" : id,
}))

export interface LiveAccessLogProps {
  nodes: ClusterNode[]
  isStreaming: boolean
  selectedNodeId: string | null
  onSelectNode: (id: string | null) => void
  mobileView?: "split" | "map" | "log"
  onMobileViewChange?: (view: "split" | "map" | "log") => void
  /** Called for requests that arrive after the first load, never for history. */
  onTrafficEvent?: (event: HttpTrafficEvent) => void
  /** Called with every request in the buffer whenever it changes. */
  onEventsChange?: (events: HttpTrafficEvent[]) => void
}

function formatClock(timestamp: string) {
  const d = new Date(timestamp)
  if (Number.isNaN(d.getTime())) return timestamp
  const pad = (n: number) => n.toString().padStart(2, "0")
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

function statusClass(code: number) {
  if (code >= 500) return "font-medium text-destructive"
  if (code >= 400) return "font-medium text-amber-600"
  if (code >= 300) return "text-muted-foreground"
  return "text-emerald-600"
}

export function LiveAccessLog({
  nodes,
  isStreaming,
  selectedNodeId,
  onSelectNode,
  mobileView,
  onMobileViewChange,
  onTrafficEvent,
  onEventsChange,
}: LiveAccessLogProps) {
  const [httpLogs, setHttpLogs] = React.useState<HttpTrafficEvent[]>([])
  const [loaded, setLoaded] = React.useState(false)
  const [loadError, setLoadError] = React.useState("")
  const [httpStatusFilter, setHttpStatusFilter] = React.useState("all")
  const [httpMethodFilter, setHttpMethodFilter] = React.useState("all")
  const [hideInternal, setHideInternal] = React.useState(true)
  const [searchQuery, setSearchQuery] = React.useState("")
  const logContainerRef = React.useRef<HTMLDivElement>(null)
  // Follows new requests until someone scrolls up, and again from the last row on.
  const following = React.useRef(true)

  const seen = React.useRef<Set<string>>(new Set())
  const buffer = React.useRef<HttpTrafficEvent[]>([])
  const isFirstLoad = React.useRef(true)
  const onTrafficEventRef = React.useRef(onTrafficEvent)
  const onEventsChangeRef = React.useRef(onEventsChange)
  React.useEffect(() => {
    onTrafficEventRef.current = onTrafficEvent
    onEventsChangeRef.current = onEventsChange
  })

  const selectedNode = nodes.find((n) => n.id === selectedNodeId)
  const filterCount =
    Number(httpStatusFilter !== "all") +
    Number(httpMethodFilter !== "all") +
    Number(hideInternal)

  // Poll the real Traefik access logs. Each line is shown once, with the
  // timestamp the server recorded.
  React.useEffect(() => {
    if (!isStreaming || nodes.length === 0) return

    let cancelled = false

    const poll = async () => {
      let rows
      try {
        rows = await getAccessLogs({ limit: 100 })
      } catch (err) {
        if (!cancelled) setLoadError(failureMessage("load the access log", err))
        return
      }
      if (cancelled) return
      setLoadError("")
      if (!Array.isArray(rows)) return

      const fresh = takeNewEvents(seen.current, rows)
      const wasFirst = isFirstLoad.current
      isFirstLoad.current = false
      setLoaded(true)
      if (fresh.length === 0) return

      buffer.current = [...buffer.current, ...fresh].slice(-BUFFER_SIZE)
      setHttpLogs(buffer.current)
      onEventsChangeRef.current?.(buffer.current)
      if (!wasFirst) {
        for (const ev of fresh) onTrafficEventRef.current?.(ev)
      }
    }

    void poll()
    const interval = setInterval(poll, POLL_INTERVAL_MS)
    return () => {
      cancelled = true
      clearInterval(interval)
    }
  }, [isStreaming, nodes.length])

  const filteredHttpLogs = React.useMemo(() => {
    return httpLogs.filter((log) => {
      if (hideInternal && isInternalTraffic(log.clientIp, log.path)) {
        return false
      }
      if (selectedNodeId && log.nodeId !== selectedNodeId) {
        return false
      }
      if (httpStatusFilter !== "all") {
        const family = Number(httpStatusFilter[0])
        if (Math.floor(log.statusCode / 100) !== family) return false
      }
      if (httpMethodFilter !== "all" && log.method !== httpMethodFilter) {
        return false
      }
      if (searchQuery.trim()) {
        const q = searchQuery.toLowerCase()
        const text =
          `${formatClock(log.timestamp)} ${log.method} ${log.path} ${log.statusCode} ${log.nodeName} ${log.clientIp} ${log.host || ""}`.toLowerCase()
        if (!text.includes(q)) return false
      }
      return true
    })
  }, [
    httpLogs,
    selectedNodeId,
    httpStatusFilter,
    httpMethodFilter,
    searchQuery,
    hideInternal,
  ])

  React.useEffect(() => {
    const list = logContainerRef.current
    if (!list) return
    const follow = () => {
      if (following.current) list.scrollTop = list.scrollHeight
    }
    follow()
    // The panel changes its height, and is hidden and shown again.
    const observer = new ResizeObserver(follow)
    observer.observe(list)
    return () => observer.disconnect()
  }, [filteredHttpLogs])

  const clearLogs = () => {
    buffer.current = []
    setHttpLogs([])
    onEventsChangeRef.current?.([])
  }

  const handleExportLogs = () => {
    const csvHeader =
      "timestamp,status,method,duration_ms,path,client_ip,node_id,host\n"
    const csvRows = filteredHttpLogs
      .map((l) =>
        [
          `"${l.timestamp}"`,
          l.statusCode,
          `"${l.method}"`,
          l.durationMs,
          `"${l.path.replace(/"/g, '""')}"`,
          `"${l.clientIp}"`,
          `"${l.nodeId}"`,
          `"${(l.host || "").replace(/"/g, '""')}"`,
        ].join(",")
      )
      .join("\n")

    const blob = new Blob([csvHeader + csvRows], {
      type: "text/csv;charset=utf-8;",
    })
    const url = URL.createObjectURL(blob)
    const a = document.createElement("a")
    a.href = url
    a.download = `tako-access-logs-${Date.now()}.csv`
    a.click()
    URL.revokeObjectURL(url)
  }

  return (
    <section
      data-live-log
      aria-label="Access log"
      className="flex h-full w-full flex-col overflow-hidden border border-border/80 bg-card"
    >
      <div className="flex shrink-0 flex-wrap items-center gap-2 border-b border-border px-3 py-1.5">
        <h2 className="text-sm font-medium whitespace-nowrap text-foreground">
          Traefik access log{" "}
          <span className="font-normal text-muted-foreground tabular-nums">
            {filteredHttpLogs.length}
          </span>
        </h2>

        {onMobileViewChange && mobileView === "log" && (
          <div className="ml-auto flex items-center border border-border bg-background p-0.5 font-mono text-xs md:hidden">
            {(["map", "split", "log"] as const).map((view) => (
              <button
                key={view}
                type="button"
                onClick={() => onMobileViewChange(view)}
                className={cn(
                  "px-1.5 py-0.5 capitalize transition-colors",
                  mobileView === view
                    ? "bg-muted font-semibold text-foreground"
                    : "text-muted-foreground hover:text-foreground"
                )}
              >
                {view}
              </button>
            ))}
          </div>
        )}

        <div className="flex min-w-0 items-center gap-2 max-md:order-last max-md:basis-full md:ml-2 md:flex-1">
          <div className="relative min-w-0 flex-1 md:max-w-xs">
            <MagnifyingGlassIcon className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              placeholder="Search..."
              aria-label="Search requests"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              className="h-8 pl-8 text-xs max-md:h-11"
            />
          </div>

          {selectedNode && (
            <Button
              variant="outline"
              size="sm"
              onClick={() => onSelectNode(null)}
              aria-label={`Show all nodes, not only ${selectedNode.name}`}
              className="min-w-0 shrink text-xs max-md:h-11"
            >
              <span className="truncate">{selectedNode.name}</span>
              <XIcon className="size-3.5" />
            </Button>
          )}

          <Popover.Root>
            <Popover.Trigger
              render={
                <Button
                  variant="outline"
                  size="sm"
                  className="text-xs max-md:h-11 md:ml-auto"
                />
              }
            >
              <FunnelSimpleIcon className="size-3.5" />
              Filter
              {filterCount > 0 && (
                <span className="text-muted-foreground tabular-nums">
                  {filterCount}
                </span>
              )}
            </Popover.Trigger>
            <Popover.Portal>
              <Popover.Positioner
                side="top"
                align="end"
                sideOffset={4}
                collisionPadding={12}
                className="z-50"
              >
                <Popover.Popup
                  data-live-log
                  aria-label="Filter requests"
                  className="w-90 max-w-[calc(100vw-1.5rem)] space-y-3 rounded-xl border border-border bg-popover p-3 text-popover-foreground shadow-lg outline-none"
                >
                  <Segmented
                    label="Status"
                    options={STATUSES}
                    value={httpStatusFilter}
                    onChange={setHttpStatusFilter}
                  />
                  <Segmented
                    label="Method"
                    options={METHODS}
                    value={httpMethodFilter}
                    onChange={setHttpMethodFilter}
                  />
                  <label
                    htmlFor="log-hide-internal"
                    className="flex min-h-8 cursor-pointer items-center gap-2 text-sm max-md:min-h-11"
                  >
                    <Checkbox
                      id="log-hide-internal"
                      checked={hideInternal}
                      onChange={(e) => setHideInternal(e.target.checked)}
                    />
                    Hide health checks and internal requests
                  </label>
                </Popover.Popup>
              </Popover.Positioner>
            </Popover.Portal>
          </Popover.Root>
        </div>

        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button
                variant="ghost"
                size="icon-sm"
                title="More actions"
                aria-label="More actions for the log"
                className={cn(
                  "text-muted-foreground max-md:size-11",
                  mobileView !== "log" && "max-md:ml-auto"
                )}
              />
            }
          >
            <DotsThreeIcon weight="bold" className="size-4" />
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            <DropdownMenuItem
              onClick={handleExportLogs}
              disabled={filteredHttpLogs.length === 0}
            >
              <DownloadSimpleIcon className="size-3.5" />
              Export CSV
            </DropdownMenuItem>
            <DropdownMenuItem
              onClick={clearLogs}
              disabled={httpLogs.length === 0}
            >
              <TrashIcon className="size-3.5" />
              Clear log
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>

      {loadError && (
        <p
          role="alert"
          className="border-b border-border px-3 py-2 text-xs text-destructive"
        >
          {loadError}
        </p>
      )}

      <div
        ref={logContainerRef}
        onScroll={(e) => {
          const { scrollHeight, scrollTop, clientHeight } = e.currentTarget
          if (clientHeight === 0) return
          following.current = scrollHeight - scrollTop - clientHeight < 24
        }}
        className="min-h-0 flex-1 overflow-y-auto py-1 font-mono text-xs select-text"
      >
        {loadError && httpLogs.length === 0 ? null : filteredHttpLogs.length ===
          0 ? (
          <p className="flex h-full items-center justify-center px-3 text-center font-sans text-muted-foreground">
            {!loaded && isStreaming
              ? "Loading access log..."
              : httpLogs.length === 0
                ? "No traffic yet. Requests appear here as Traefik logs them."
                : "No requests match the current filter."}
          </p>
        ) : (
          <ul>
            {filteredHttpLogs.map((entry) => (
              <li
                key={entry.id}
                className="grid grid-cols-[3.75rem_1.75rem_3.25rem_minmax(0,1fr)_auto] items-center gap-x-2 px-3 py-0.5 hover:bg-muted md:grid-cols-[3.75rem_1.75rem_3.75rem_minmax(0,1fr)_minmax(0,9rem)_5.5rem] md:gap-x-4 lg:grid-cols-[3.75rem_1.75rem_3.75rem_minmax(0,1fr)_minmax(0,9rem)_minmax(0,11rem)_5.5rem]"
              >
                <span className="text-muted-foreground">
                  {formatClock(entry.timestamp)}
                </span>
                <span className={statusClass(entry.statusCode)}>
                  {entry.statusCode}
                </span>
                <span className="text-muted-foreground">{entry.method}</span>
                <span
                  className="truncate text-foreground"
                  title={`${entry.host ?? ""}${entry.path}`}
                >
                  {entry.host && (
                    <span className="hidden text-muted-foreground lg:inline">
                      {entry.host}
                    </span>
                  )}
                  {entry.path}
                </span>
                <button
                  type="button"
                  onClick={() => onSelectNode(entry.nodeId)}
                  title={`Show only ${entry.nodeName || entry.nodeId}`}
                  className="truncate text-left text-muted-foreground hover:text-foreground hover:underline max-md:col-start-4 max-md:row-start-2"
                >
                  {entry.nodeName || entry.nodeId}
                </button>
                <span className="hidden truncate text-muted-foreground lg:block">
                  {entry.clientIp}
                </span>
                <span
                  className={cn(
                    "text-right tabular-nums max-md:col-start-5 max-md:row-start-1",
                    entry.durationMs >= 1000
                      ? "text-destructive"
                      : entry.durationMs >= 350
                        ? "text-amber-600"
                        : "text-muted-foreground"
                  )}
                >
                  {entry.durationMs.toFixed(1)} ms
                </span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  )
}

"use client"

import * as React from "react"
import {
  ArrowDown,
  Download,
  Globe,
  Pause,
  Play,
  Search,
  Shield,
  Trash2,
  X,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  SearchableSelect,
  SelectOption,
} from "@/components/ui/searchable-select"
import { takeNewEvents } from "@/lib/access-log-stream"
import { failureMessage } from "@/lib/failure"
import { isInternalTraffic } from "@/lib/node-geo"
import { buildNodeSelectOptions } from "@/lib/node-select-options"
import { cn } from "@/lib/utils"
import { getAccessLogs } from "@/services/monitoring.service"
import { ClusterNode, type HttpTrafficEvent } from "@/types/platform"

const POLL_INTERVAL_MS = 3000
const BUFFER_SIZE = 250

export interface LiveAccessLogProps {
  nodes: ClusterNode[]
  isStreaming: boolean
  onToggleStreaming: () => void
  selectedNodeId?: string | null
  onSelectNode?: (id: string | null) => void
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

export function LiveAccessLog({
  nodes,
  isStreaming,
  onToggleStreaming,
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
  const [internalFilterNode, setInternalFilterNode] = React.useState("all")
  const [searchQuery, setSearchQuery] = React.useState("")
  const [autoScroll, setAutoScroll] = React.useState(true)
  const logContainerRef = React.useRef<HTMLDivElement>(null)

  const seen = React.useRef<Set<string>>(new Set())
  const buffer = React.useRef<HttpTrafficEvent[]>([])
  const isFirstLoad = React.useRef(true)
  const onTrafficEventRef = React.useRef(onTrafficEvent)
  const onEventsChangeRef = React.useRef(onEventsChange)
  React.useEffect(() => {
    onTrafficEventRef.current = onTrafficEvent
    onEventsChangeRef.current = onEventsChange
  })

  const activeFilterNode =
    selectedNodeId !== undefined ? selectedNodeId || "all" : internalFilterNode

  const handleSelectNode = (val: string) => {
    setInternalFilterNode(val)
    onSelectNode?.(val === "all" ? null : val)
  }

  const nodeOptions: SelectOption[] = React.useMemo(
    () =>
      buildNodeSelectOptions(nodes, {
        label: "All Nodes (Entire Cluster)",
        description: `${nodes.length} nodes connected`,
      }),
    [nodes]
  )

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

  React.useEffect(() => {
    if (autoScroll && logContainerRef.current) {
      logContainerRef.current.scrollTop = logContainerRef.current.scrollHeight
    }
  }, [httpLogs, autoScroll])

  const filteredHttpLogs = React.useMemo(() => {
    return httpLogs.filter((log) => {
      if (hideInternal && isInternalTraffic(log.clientIp, log.path)) {
        return false
      }
      if (activeFilterNode !== "all" && log.nodeId !== activeFilterNode) {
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
    activeFilterNode,
    httpStatusFilter,
    httpMethodFilter,
    searchQuery,
    hideInternal,
  ])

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
    <div className="flex h-full w-full flex-col overflow-hidden border border-border/80 bg-card/80">
      <div className="flex flex-col gap-1.5 border-b border-border/80 p-2 sm:gap-2 sm:px-3 sm:py-2">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-1.5 sm:gap-2">
            <Globe className="size-3.5 text-muted-foreground" />
            <span className="font-mono text-[10.5px] font-semibold whitespace-nowrap sm:text-xs">
              Traefik access log
            </span>
            <span className="bg-muted px-1 font-mono text-xs text-muted-foreground">
              {filteredHttpLogs.length}
            </span>
            <span
              className={cn(
                "size-1.5 shrink-0",
                isStreaming ? "bg-emerald-500" : "bg-amber-500"
              )}
              title={isStreaming ? "Updating" : "Paused"}
            />
          </div>

          <div className="flex items-center gap-1">
            {onMobileViewChange && mobileView === "log" && (
              <div className="mr-1 flex items-center border border-border/70 bg-background/90 p-0.5 font-mono text-xs md:hidden">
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

            <Button
              size="sm"
              variant={autoScroll ? "default" : "outline"}
              onClick={() => setAutoScroll((prev) => !prev)}
              className="h-6.5 gap-1 px-1.5 text-[10.5px] sm:h-7 sm:px-2 sm:text-xs"
              title={autoScroll ? "Auto-scroll active" : "Auto-scroll paused"}
            >
              <ArrowDown className="size-3" />
              <span className="hidden sm:inline xl:hidden">Scroll</span>
            </Button>

            <Button
              size="sm"
              variant="outline"
              onClick={onToggleStreaming}
              className="h-6.5 gap-1 px-1.5 text-[10.5px] sm:h-7 sm:px-2 sm:text-xs"
              title={isStreaming ? "Pause updates" : "Resume updates"}
            >
              {isStreaming ? (
                <>
                  <Pause className="size-3 text-amber-500" />
                  <span className="hidden sm:inline xl:hidden">Pause</span>
                </>
              ) : (
                <>
                  <Play className="size-3 text-emerald-500" />
                  <span className="hidden sm:inline xl:hidden">Resume</span>
                </>
              )}
            </Button>

            <Button
              size="icon-xs"
              variant="ghost"
              onClick={clearLogs}
              className="size-6.5 text-muted-foreground hover:text-foreground sm:size-7"
              title="Clear buffer"
              aria-label="Clear log buffer"
            >
              <Trash2 className="size-3" />
            </Button>

            <Button
              size="sm"
              variant="outline"
              onClick={handleExportLogs}
              className="h-6.5 gap-1 px-1.5 text-[10.5px] text-muted-foreground hover:text-foreground sm:h-7 sm:px-2 sm:text-xs"
              title="Export filtered access logs"
            >
              <Download className="size-3" />
              <span className="hidden sm:inline xl:hidden">Export</span>
            </Button>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-1.5 font-mono text-xs">
          <div className="flex shrink-0 items-center border border-border/70 bg-background/80 p-0.5">
            {["all", "2xx", "3xx", "4xx", "5xx"].map((status) => (
              <button
                key={status}
                type="button"
                onClick={() => setHttpStatusFilter(status)}
                className={cn(
                  "px-1.5 py-0.5 tk-label transition-colors sm:px-2",
                  httpStatusFilter === status
                    ? status === "5xx"
                      ? "bg-red-500 font-bold text-white"
                      : status === "4xx"
                        ? "bg-amber-500 font-bold text-white"
                        : "bg-muted font-semibold text-foreground"
                    : "text-muted-foreground hover:text-foreground"
                )}
              >
                {status}
              </button>
            ))}
          </div>

          <div className="hidden shrink-0 items-center border border-border/70 bg-background/80 p-0.5 md:flex">
            {["all", "GET", "POST", "PUT", "DELETE"].map((method) => (
              <button
                key={method}
                type="button"
                onClick={() => setHttpMethodFilter(method)}
                className={cn(
                  "px-1.5 py-0.5 tk-label transition-colors sm:px-2",
                  httpMethodFilter === method
                    ? "bg-muted font-semibold text-foreground"
                    : "text-muted-foreground hover:text-foreground"
                )}
              >
                {method}
              </button>
            ))}
          </div>

          <button
            type="button"
            onClick={() => setHideInternal((prev) => !prev)}
            className={cn(
              "hidden shrink-0 items-center gap-1 border px-2 py-0.5 text-xs font-medium transition-colors sm:inline-flex sm:text-xs",
              hideInternal
                ? "border-border bg-muted font-semibold text-primary"
                : "border-border/70 bg-background/80 text-muted-foreground hover:text-foreground"
            )}
            title={
              hideInternal
                ? "Hiding internal traffic (health checks, loopback). Click to show all."
                : "Showing all traffic including internal. Click to hide."
            }
          >
            <Shield className="size-3" />
            <span>{hideInternal ? "Hide Internal" : "Show Internal"}</span>
          </button>

          <div className="relative flex min-w-32 flex-1 items-center sm:max-w-48 xl:max-w-none">
            <Search className="pointer-events-none absolute left-2 size-3 text-muted-foreground" />
            <Input
              type="text"
              placeholder="Filter path, IP, host..."
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              className="h-6.5 w-full border-border/70 bg-background/80 pr-5 pl-6 font-mono text-[10.5px] text-foreground placeholder:text-muted-foreground focus-visible:ring-1 focus-visible:ring-ring sm:h-7 sm:pr-6 sm:pl-6.5 sm:text-xs"
            />
            {searchQuery && (
              <button
                type="button"
                onClick={() => setSearchQuery("")}
                className="absolute right-1.5 flex size-3.5 items-center justify-center text-muted-foreground hover:text-foreground sm:size-4"
                aria-label="Clear filter"
              >
                <X className="size-2.5 sm:size-3" />
              </button>
            )}
          </div>

          <div className="hidden w-40 sm:block sm:w-48 lg:w-56 xl:w-full">
            <SearchableSelect
              options={nodeOptions}
              value={activeFilterNode}
              onChange={handleSelectNode}
              placeholder="Filter by node..."
              searchPlaceholder="Search cluster node..."
              size="sm"
            />
          </div>
        </div>
      </div>

      {loadError && (
        <p
          role="alert"
          className="border-b border-border/80 px-3 py-2 text-xs text-destructive"
        >
          {loadError}
        </p>
      )}

      <div
        ref={logContainerRef}
        className="flex-1 [scrollbar-gutter:stable] overflow-y-auto p-2 font-mono text-[10.5px] leading-relaxed select-text sm:p-3 sm:text-[11.5px]"
      >
        {loadError && httpLogs.length === 0 ? null : filteredHttpLogs.length ===
          0 ? (
          <div className="flex h-full flex-col items-center justify-center gap-1.5 text-center text-xs text-muted-foreground">
            <Globe className="size-5 opacity-40" />
            <span>
              {!loaded && isStreaming
                ? "Loading access log..."
                : httpLogs.length === 0
                  ? "No traffic yet. Requests appear here as Traefik logs them."
                  : "No requests match the current filter."}
            </span>
          </div>
        ) : (
          <div className="space-y-1">
            {filteredHttpLogs.map((entry) => {
              const is2xx = entry.statusCode >= 200 && entry.statusCode < 300
              const is3xx = entry.statusCode >= 300 && entry.statusCode < 400
              const is4xx = entry.statusCode >= 400 && entry.statusCode < 500
              const is5xx = entry.statusCode >= 500

              return (
                <div
                  key={entry.id}
                  className={cn(
                    "flex flex-wrap items-center gap-x-2 px-1.5 py-0.5 transition-colors",
                    is5xx
                      ? "border-l-2 border-red-500 bg-red-500/10 font-medium text-red-700 dark:bg-red-950/40 dark:text-red-300"
                      : is4xx
                        ? "border-l-2 border-amber-500 bg-amber-500/10 text-amber-800 dark:bg-amber-950/30 dark:text-amber-300"
                        : "text-foreground/90 hover:bg-muted/30"
                  )}
                >
                  {/* Timestamp */}
                  <span className="shrink-0 text-xs text-muted-foreground/70 sm:text-xs">
                    [{formatClock(entry.timestamp)}]
                  </span>

                  {/* Status Code */}
                  <span
                    className={cn(
                      "py-0.2 shrink-0 px-1 text-xs font-bold sm:text-[9.5px]",
                      is2xx
                        ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400"
                        : is3xx
                          ? "bg-sky-500/15 text-sky-700 dark:text-sky-400"
                          : is4xx
                            ? "bg-amber-500/15 text-amber-800 dark:text-amber-400"
                            : "bg-red-500/20 text-red-700 dark:text-red-400"
                    )}
                  >
                    {entry.statusCode}
                  </span>

                  {/* Method */}
                  <span
                    className={cn(
                      "py-0.2 shrink-0 px-1 tk-label",
                      entry.method === "GET"
                        ? "bg-blue-500/10 text-blue-600 dark:text-blue-400"
                        : entry.method === "POST"
                          ? "bg-emerald-500/10 text-emerald-600 dark:text-emerald-400"
                          : entry.method === "PUT"
                            ? "bg-amber-500/10 text-amber-600 dark:text-amber-400"
                            : "bg-red-500/10 text-red-600 dark:text-red-400"
                    )}
                  >
                    {entry.method}
                  </span>

                  {/* Duration / Latency with Slow Request Highlighting */}
                  <span
                    className={cn(
                      "py-0.2 shrink-0 px-1 text-xs transition-colors sm:text-[10.5px]",
                      entry.durationMs >= 1000
                        ? "border border-red-500/40 bg-red-950/40 font-bold text-red-300"
                        : entry.durationMs >= 350
                          ? "border border-amber-500/40 bg-amber-950/40 font-medium text-amber-300"
                          : "text-muted-foreground"
                    )}
                    title={
                      entry.durationMs >= 1000
                        ? "Critical slow request: >=1000ms"
                        : entry.durationMs >= 350
                          ? "Moderate latency: >=350ms"
                          : undefined
                    }
                  >
                    {entry.durationMs.toFixed(1)}ms
                  </span>

                  {/* Path */}
                  <span
                    className="max-w-56 min-w-0 truncate font-semibold text-foreground sm:max-w-xs md:max-w-sm"
                    title={entry.path}
                  >
                    {entry.path}
                  </span>

                  {/* Node Tag (Click to filter by node) */}
                  <button
                    type="button"
                    onClick={() => handleSelectNode(entry.nodeId)}
                    className="py-0.2 shrink-0 cursor-pointer bg-muted/60 px-1 text-[9.5px] font-medium text-muted-foreground hover:bg-muted hover:text-foreground"
                    title={`Filter to node ${entry.nodeName || entry.nodeId}`}
                  >
                    [{entry.nodeName || entry.nodeId}]
                  </button>

                  {/* Client IP & Host */}
                  <span className="hidden text-xs text-muted-foreground/75 lg:inline">
                    from {entry.clientIp}
                    {entry.host ? ` -> ${entry.host}` : ""}
                  </span>
                </div>
              )
            })}
          </div>
        )}
      </div>
    </div>
  )
}

"use client"

import * as React from "react"
import {
  ArrowDown,
  Check,
  Copy,
  Download,
  Pause,
  Play,
  Search,
  ScrollText,
  Trash2,
  X,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  SearchableSelect,
  type SelectOption,
} from "@/components/ui/searchable-select"
import { useServiceLogs } from "@/hooks/use-deployments"
import { copyToClipboard } from "@/lib/clipboard"
import { cn } from "@/lib/utils"
import { SERVICE_STATUS, type ProjectService } from "@/types/platform"

type ServiceLogLevel = "info" | "warn" | "error"

interface ServiceLogEntry {
  id: string
  timestamp: string
  level: ServiceLogLevel
  container: string
  message: string
}

interface ServiceLogsTabProps {
  service: ProjectService
}

const MAX_LOG_ENTRIES = 500
const STREAM_INTERVAL_MS = 2500

function formatTimestamp(date: Date) {
  const pad = (value: number) => value.toString().padStart(2, "0")
  const padMs = (value: number) => value.toString().padStart(3, "0")

  return `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}.${padMs(date.getMilliseconds())}`
}

function parseRawContainerLogs(
  rawText: string,
  containerName: string
): ServiceLogEntry[] {
  if (!rawText || !rawText.trim()) return []
  const lines = rawText.split("\n").filter((l) => l.trim().length > 0)
  return lines.map((line, idx) => {
    let timestamp = formatTimestamp(new Date())
    let message = line
    const match = line.match(/^\[(.*?)\]\s*(.*)$/)
    if (match) {
      timestamp = match[1]
      message = match[2]
    }

    let level: ServiceLogLevel = "info"
    if (/(error|failed|fatal|panic|exception)/i.test(line)) {
      level = "error"
    } else if (/(warn|warning)/i.test(line)) {
      level = "warn"
    }

    return {
      id: `real-log-${idx}-${line.slice(0, 16)}`,
      timestamp,
      level,
      container: containerName,
      message,
    }
  })
}

function getContainerNames(service: ProjectService) {
  const main = `tako-app-${service.slug}`

  return {
    main,
    sidecar: `${main}_sidecar`,
  }
}

export function ServiceLogsTab({ service }: ServiceLogsTabProps) {
  const [logs, setLogs] = React.useState<ServiceLogEntry[]>([])
  const [isStreaming, setIsStreaming] = React.useState(true)
  const [containerFilter, setContainerFilter] = React.useState("all")
  const [levelFilter, setLevelFilter] = React.useState<string>("all")
  const [searchQuery, setSearchQuery] = React.useState("")
  const [autoScroll, setAutoScroll] = React.useState(true)
  const [copied, setCopied] = React.useState(false)

  const logContainerRef = React.useRef<HTMLDivElement>(null)

  const { main, sidecar } = getContainerNames(service)
  const canStream = service.status === SERVICE_STATUS.RUNNING
  const streamActive = isStreaming && canStream

  const containerOptions: SelectOption[] = React.useMemo(
    () => [
      { value: "all", label: "All containers" },
      { value: main, label: main },
      { value: sidecar, label: sidecar },
    ],
    [main, sidecar]
  )

  const targetContainer = containerFilter === "all" ? main : containerFilter
  const { data: rawLogs, isPending: isLogsPending } = useServiceLogs(
    service.id,
    targetContainer,
    100,
    streamActive
  )

  React.useEffect(() => {
    if (typeof rawLogs !== "string") return
    if (rawLogs.trim().length === 0) {
      setLogs([])
      return
    }
    const parsed = parseRawContainerLogs(rawLogs, targetContainer)
    setLogs(parsed.slice(-MAX_LOG_ENTRIES))
  }, [rawLogs, targetContainer])

  const filteredLogs = React.useMemo(() => {
    return logs.filter((entry) => {
      if (levelFilter !== "all" && entry.level !== levelFilter) return false
      if (containerFilter !== "all" && entry.container !== containerFilter) {
        return false
      }

      if (searchQuery.trim()) {
        const query = searchQuery.toLowerCase()
        const text =
          `${entry.timestamp} ${entry.container} ${entry.message}`.toLowerCase()

        if (!text.includes(query)) return false
      }

      return true
    })
  }, [logs, levelFilter, containerFilter, searchQuery])

  React.useEffect(() => {
    if (!autoScroll) return

    const node = logContainerRef.current
    if (!node) return

    const frame = requestAnimationFrame(() => {
      node.scrollTop = node.scrollHeight
    })

    return () => cancelAnimationFrame(frame)
  }, [filteredLogs, autoScroll])

  const formatLogLine = (entry: ServiceLogEntry) =>
    `[${entry.timestamp}] ${entry.level.toUpperCase()} [${entry.container}] ${entry.message}`

  const copyLogs = async () => {
    const content = filteredLogs.map(formatLogLine).join("\n")

    if (await copyToClipboard(content)) {
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    }
  }

  const downloadLogs = () => {
    const content = filteredLogs.map(formatLogLine).join("\n")
    const blob = new Blob([content], { type: "text/plain;charset=utf-8" })
    const url = URL.createObjectURL(blob)
    const anchor = document.createElement("a")

    anchor.href = url
    anchor.download = `${service.slug}-logs.txt`
    anchor.click()
    URL.revokeObjectURL(url)
  }

  const clearLogs = () => setLogs([])

  return (
    <div className="flex h-[560px] w-full flex-col overflow-hidden rounded-xl border border-border/80 bg-card/80 shadow-lg backdrop-blur-md">
      <div className="flex flex-col gap-2 border-b border-border/80 bg-muted/40 px-3 py-2 xl:flex-row xl:items-center xl:justify-between">
        <div className="flex items-center gap-2">
          <ScrollText className="size-4 text-primary" />
          <span className="font-mono text-xs font-bold tracking-tight text-foreground">
            SERVICE LOG STREAM
          </span>
          <span className="rounded bg-muted px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">
            {filteredLogs.length} lines
          </span>
          <span
            className={cn(
              "flex size-1.5 rounded-full",
              streamActive ? "animate-pulse bg-emerald-500" : "bg-amber-500"
            )}
          />
          <span className="font-mono text-[10px] text-muted-foreground uppercase">
            {streamActive ? "live" : canStream ? "paused" : "idle"}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2 font-mono text-xs">
          <div className="w-full sm:w-56">
            <SearchableSelect
              options={containerOptions}
              value={containerFilter}
              onChange={setContainerFilter}
              placeholder="Filter container..."
              searchPlaceholder="Search container..."
              size="sm"
            />
          </div>

          <div className="flex w-full items-center rounded-md border border-border/70 bg-background/80 p-0.5 sm:w-auto">
            {["all", "error", "warn", "info"].map((level) => (
              <button
                key={level}
                type="button"
                onClick={() => setLevelFilter(level)}
                className={cn(
                  "flex-1 rounded px-2 py-0.5 text-[11px] font-medium uppercase transition-colors sm:flex-none",
                  levelFilter === level
                    ? level === "error"
                      ? "bg-red-500 font-bold text-white"
                      : level === "warn"
                        ? "bg-amber-500 font-bold text-white"
                        : "bg-primary font-semibold text-primary-foreground"
                    : "text-muted-foreground hover:text-foreground"
                )}
              >
                {level}
              </button>
            ))}
          </div>

          <div className="relative flex min-w-24 flex-1 items-center sm:flex-none">
            <Search className="pointer-events-none absolute left-2 size-3 text-muted-foreground" />
            <Input
              type="text"
              placeholder="Search logs..."
              value={searchQuery}
              onChange={(event) => setSearchQuery(event.target.value)}
              className="h-7 w-full rounded border-border/70 bg-background/80 pr-6 pl-6.5 font-mono text-[11px] text-foreground shadow-2xs placeholder:text-muted-foreground focus-visible:ring-1 focus-visible:ring-ring sm:w-44"
            />
            {searchQuery && (
              <button
                type="button"
                onClick={() => setSearchQuery("")}
                className="absolute right-1.5 flex size-4 items-center justify-center rounded-xs text-muted-foreground hover:text-foreground"
                aria-label="Clear search"
              >
                <X className="size-3" />
              </button>
            )}
          </div>

          <Button
            size="sm"
            variant={autoScroll ? "default" : "outline"}
            onClick={() => setAutoScroll((previous) => !previous)}
            className="h-7 gap-1 px-2 text-[11px]"
            title={autoScroll ? "Auto-scroll active" : "Auto-scroll paused"}
          >
            <ArrowDown className="size-3" />
            <span className="hidden sm:inline">Scroll</span>
          </Button>

          <Button
            size="sm"
            variant="outline"
            disabled={!canStream}
            onClick={() => setIsStreaming((previous) => !previous)}
            className="h-7 gap-1 px-2 text-[11px]"
            title={
              canStream
                ? isStreaming
                  ? "Pause log stream"
                  : "Resume log stream"
                : "Service is not running"
            }
          >
            {isStreaming && canStream ? (
              <>
                <Pause className="size-3 text-amber-500" />
                <span className="hidden sm:inline">Pause</span>
              </>
            ) : (
              <>
                <Play className="size-3 text-emerald-500" />
                <span className="hidden sm:inline">Resume</span>
              </>
            )}
          </Button>

          <Button
            type="button"
            size="icon-xs"
            variant="ghost"
            onClick={copyLogs}
            disabled={filteredLogs.length === 0}
            className="size-7 text-muted-foreground hover:text-foreground"
            title={copied ? "Copied visible logs" : "Copy visible logs"}
            aria-label={copied ? "Copied visible logs" : "Copy visible logs"}
          >
            {copied ? (
              <Check className="size-3 text-emerald-500" />
            ) : (
              <Copy className="size-3" />
            )}
          </Button>

          <Button
            size="icon-xs"
            variant="ghost"
            onClick={downloadLogs}
            disabled={filteredLogs.length === 0}
            className="size-7 text-muted-foreground hover:text-foreground"
            title="Download visible logs"
            aria-label="Download visible logs"
          >
            <Download className="size-3" />
          </Button>

          <Button
            size="icon-xs"
            variant="ghost"
            onClick={clearLogs}
            className="size-7 text-muted-foreground hover:text-foreground"
            title="Clear log buffer"
            aria-label="Clear log buffer"
          >
            <Trash2 className="size-3" />
          </Button>
        </div>
      </div>

      <div
        ref={logContainerRef}
        className="min-h-0 flex-1 [scrollbar-gutter:stable] overflow-y-auto p-3 font-mono text-[11.5px] leading-relaxed select-text"
      >
        {filteredLogs.length === 0 ? (
          <div className="flex h-full items-center justify-center text-xs text-muted-foreground">
            {isLogsPending && streamActive
              ? "Connecting to container log stream..."
              : logs.length === 0
                ? "No container logs available yet."
                : "No service logs matching the current filter."}
          </div>
        ) : (
          <div className="space-y-1">
            {filteredLogs.map((entry) => {
              const isError = entry.level === "error"
              const isWarn = entry.level === "warn"
              const containerLabel =
                entry.container === sidecar ? "sidecar" : "main"

              return (
                <div
                  key={entry.id}
                  className={cn(
                    "flex flex-wrap items-baseline gap-x-2 rounded px-1.5 py-0.5 transition-colors",
                    isError
                      ? "border-l-2 border-red-500 bg-red-500/10 font-medium text-red-700 dark:bg-red-950/40 dark:text-red-300"
                      : isWarn
                        ? "border-l-2 border-amber-500 bg-amber-500/10 text-amber-800 dark:bg-amber-950/30 dark:text-amber-300"
                        : "text-foreground/90 hover:bg-muted/30"
                  )}
                >
                  <span className="shrink-0 text-muted-foreground/70">
                    [{entry.timestamp}]
                  </span>

                  <span
                    className={cn(
                      "shrink-0 rounded px-1 text-[9px] font-bold uppercase",
                      isError
                        ? "border border-red-500/30 bg-red-500/15 text-red-700 dark:border-red-500/40 dark:bg-red-500/20 dark:text-red-400"
                        : isWarn
                          ? "border border-amber-500/30 bg-amber-500/15 text-amber-800 dark:border-amber-500/40 dark:bg-amber-500/20 dark:text-amber-400"
                          : "bg-muted text-muted-foreground"
                    )}
                  >
                    {entry.level}
                  </span>

                  <span
                    className="shrink-0 rounded bg-muted px-1 text-[9px] font-semibold text-muted-foreground uppercase"
                    title={entry.container}
                  >
                    {containerLabel}
                  </span>

                  <span className="break-all">{entry.message}</span>
                </div>
              )
            })}
          </div>
        )}
      </div>
    </div>
  )
}

"use client"

import * as React from "react"
import {
  ArrowDownIcon,
  CheckIcon,
  CopyIcon,
  DownloadSimpleIcon,
  MagnifyingGlassIcon,
  PauseIcon,
  PlayIcon,
  ScrollIcon,
  TrashIcon,
  XIcon,
} from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { SearchableSelect } from "@/components/ui/searchable-select"
import { useServiceLogs } from "@/hooks/use-deployments"
import { copyToClipboard } from "@/lib/clipboard"
import { getMainContainer, getServiceContainers } from "@/lib/container"
import {
  formatLogTime,
  parseServiceLogs,
  type ServiceLogEntry,
} from "@/lib/service-logs"
import { cn } from "@/lib/utils"
import { SERVICE_STATUS, type ProjectService } from "@/types/platform"

interface ServiceLogsTabProps {
  service: ProjectService
}

const LOG_LINES = 500

export function ServiceLogsTab({ service }: ServiceLogsTabProps) {
  const [preferredContainer, setPreferredContainer] = React.useState("")
  const [clearedLogs, setClearedLogs] = React.useState<string>()
  const [isStreaming, setIsStreaming] = React.useState(true)
  const [levelFilter, setLevelFilter] = React.useState<string>("all")
  const [searchQuery, setSearchQuery] = React.useState("")
  const [autoScroll, setAutoScroll] = React.useState(true)
  const [copied, setCopied] = React.useState(false)

  const logContainerRef = React.useRef<HTMLDivElement>(null)

  const containers = getServiceContainers(service)
  const container = (
    containers.find((c) => c.name === preferredContainer) ??
    getMainContainer(service) ??
    containers[0]
  ).name
  const canStream =
    service.status === SERVICE_STATUS.RUNNING ||
    service.status === SERVICE_STATUS.MAINTENANCE
  const streamActive = isStreaming && canStream

  const {
    data: rawLogs = "",
    isPending,
    error,
  } = useServiceLogs(service.id, container, LOG_LINES, streamActive)

  const logs = React.useMemo(
    () => (rawLogs === clearedLogs ? [] : parseServiceLogs(rawLogs)),
    [rawLogs, clearedLogs]
  )

  const filteredLogs = React.useMemo(() => {
    return logs.filter((entry) => {
      if (levelFilter !== "all" && entry.level !== levelFilter) return false
      if (searchQuery.trim()) {
        const query = searchQuery.toLowerCase()
        const text =
          `${formatLogTime(entry.timestamp)} ${entry.message}`.toLowerCase()

        if (!text.includes(query)) return false
      }

      return true
    })
  }, [logs, levelFilter, searchQuery])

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
    `${entry.timestamp ? `[${entry.timestamp}] ` : ""}${entry.level.toUpperCase()} [${container}] ${entry.message}`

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

  const clearLogs = () => setClearedLogs(rawLogs)

  return (
    <div className="tk-enter flex h-[560px] w-full flex-col overflow-hidden border border-border bg-card">
      <div className="flex flex-col gap-2 border-b border-border/80 px-3 py-2 xl:flex-row xl:items-center xl:justify-between">
        <div className="flex items-center gap-2">
          <ScrollIcon className="size-4 text-primary" />
          <span className="font-mono text-xs font-bold tracking-tight text-foreground">
            Logs
          </span>
          <span className="bg-muted px-1.5 py-0.5 font-mono text-xs text-muted-foreground">
            {filteredLogs.length} lines
          </span>
          <span
            className={cn(
              "flex size-1.5",
              streamActive ? "animate-pulse bg-emerald-500" : "bg-amber-500"
            )}
          />
          <span className="tk-label text-muted-foreground">
            {streamActive ? "live" : canStream ? "paused" : "idle"}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2 font-mono text-xs">
          {containers.length > 1 ? (
            <div className="w-full sm:w-44">
              <SearchableSelect
                size="sm"
                value={container}
                onChange={(name) => {
                  setPreferredContainer(name)
                  setClearedLogs(undefined)
                }}
                options={containers.map((c) => ({
                  value: c.name,
                  label: `${c.name}${c.isMain ? " (main)" : ""}`,
                }))}
                aria-label="Container"
              />
            </div>
          ) : (
            <span className="bg-muted px-1.5 py-0.5 font-mono text-xs text-muted-foreground">
              {container}
            </span>
          )}

          <div className="flex w-full items-center gap-0.5 sm:w-auto">
            {["all", "error", "warn", "info"].map((level) => (
              <button
                key={level}
                type="button"
                onClick={() => setLevelFilter(level)}
                className={cn(
                  "flex-1 px-2 py-0.5 tk-label transition-colors sm:flex-none",
                  levelFilter === level
                    ? level === "error"
                      ? "bg-red-500 font-bold text-white"
                      : level === "warn"
                        ? "bg-amber-500 font-bold text-white"
                        : "bg-muted font-semibold text-foreground"
                    : "text-muted-foreground hover:text-foreground"
                )}
              >
                {level}
              </button>
            ))}
          </div>

          <div className="relative flex min-w-24 flex-1 items-center sm:flex-none">
            <MagnifyingGlassIcon className="pointer-events-none absolute left-2 size-3 text-muted-foreground" />
            <Input
              type="text"
              placeholder="Search..."
              aria-label="Search logs"
              value={searchQuery}
              onChange={(event) => setSearchQuery(event.target.value)}
              className="h-7 w-full border-border/70 bg-background/80 pr-6 pl-6.5 font-mono text-xs text-foreground placeholder:text-muted-foreground sm:w-44"
            />
            {searchQuery && (
              <button
                type="button"
                onClick={() => setSearchQuery("")}
                className="absolute right-1.5 flex size-4 items-center justify-center text-muted-foreground hover:text-foreground"
                aria-label="Clear search"
              >
                <XIcon className="size-3" />
              </button>
            )}
          </div>

          <Button
            size="sm"
            variant={autoScroll ? "default" : "outline"}
            onClick={() => setAutoScroll((previous) => !previous)}
            className="h-7 gap-1 px-2 text-xs"
            title={autoScroll ? "Auto-scroll active" : "Auto-scroll paused"}
          >
            <ArrowDownIcon className="size-3" />
            <span className="hidden sm:inline">Scroll</span>
          </Button>

          <Button
            size="sm"
            variant="outline"
            disabled={!canStream}
            onClick={() => setIsStreaming((previous) => !previous)}
            className="h-7 gap-1 px-2 text-xs"
            title={
              canStream
                ? isStreaming
                  ? "Pause updates"
                  : "Resume updates"
                : "Service is not running"
            }
          >
            {isStreaming && canStream ? (
              <>
                <PauseIcon className="size-3 text-amber-500" />
                <span className="hidden sm:inline">Pause</span>
              </>
            ) : (
              <>
                <PlayIcon className="size-3 text-emerald-500" />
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
              <CheckIcon className="size-3 text-emerald-500" />
            ) : (
              <CopyIcon className="size-3" />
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
            <DownloadSimpleIcon className="size-3" />
          </Button>

          <Button
            size="icon-xs"
            variant="ghost"
            onClick={clearLogs}
            className="size-7 text-muted-foreground hover:text-foreground"
            title="Clear log buffer"
            aria-label="Clear log buffer"
          >
            <TrashIcon className="size-3" />
          </Button>
        </div>
      </div>

      {error && (
        <div
          role="alert"
          className="border-b border-border px-3 py-2 text-xs text-destructive"
        >
          Could not load the logs: {error.message}
        </div>
      )}

      <div
        ref={logContainerRef}
        className="min-h-0 flex-1 [scrollbar-gutter:stable] overflow-y-auto p-3 font-mono text-[11.5px] leading-relaxed select-text"
      >
        {filteredLogs.length === 0 ? (
          <div className="flex h-full items-center justify-center text-xs text-muted-foreground">
            {isPending
              ? "Loading logs..."
              : logs.length > 0
                ? "No service logs matching the current filter."
                : !error && "No container logs available yet."}
          </div>
        ) : (
          <div className="space-y-1">
            {filteredLogs.map((entry, index) => {
              const isError = entry.level === "error"
              const isWarn = entry.level === "warn"

              return (
                <div
                  key={`${entry.timestamp}-${index}`}
                  className={cn(
                    "flex flex-wrap items-baseline gap-x-2 px-1.5 py-0.5 transition-colors",
                    isError
                      ? "border-l-2 border-red-500 bg-red-500/10 font-medium text-red-700 dark:bg-red-950/40 dark:text-red-300"
                      : isWarn
                        ? "border-l-2 border-amber-500 bg-amber-500/10 text-amber-800 dark:bg-amber-950/30 dark:text-amber-300"
                        : "text-foreground/90 hover:bg-muted/30"
                  )}
                >
                  <span className="shrink-0 text-muted-foreground/70">
                    {formatLogTime(entry.timestamp)}
                  </span>

                  <span
                    className={cn(
                      "shrink-0 px-1 tk-label",
                      isError
                        ? "border border-red-500/30 bg-red-500/15 text-red-700 dark:border-red-500/40 dark:bg-red-500/20 dark:text-red-400"
                        : isWarn
                          ? "border border-amber-500/30 bg-amber-500/15 text-amber-800 dark:border-amber-500/40 dark:bg-amber-500/20 dark:text-amber-400"
                          : "bg-muted text-muted-foreground"
                    )}
                  >
                    {entry.level}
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

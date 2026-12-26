"use client"

import * as React from "react"
import {
  ArrowDownIcon,
  CheckIcon,
  CopyIcon,
  DotsThreeIcon,
  DownloadSimpleIcon,
  PauseIcon,
  PlayIcon,
  TrashIcon,
} from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { FilterBar } from "@/components/ui/filter-bar"
import { Segmented } from "@/components/ui/segmented"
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
const LOG_LEVELS = ["all", "info", "warn", "error"].map((id) => ({
  id,
  label: id[0].toUpperCase() + id.slice(1),
}))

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
    <div className="tk-enter flex h-[70dvh] w-full flex-col overflow-hidden border border-border bg-card sm:h-[560px]">
      <div className="flex flex-wrap items-center gap-2 border-b border-border/80 px-3 py-2">
        <span className="flex items-center gap-2 text-xs text-muted-foreground max-sm:hidden">
          <span
            className={cn(
              "size-1.5",
              streamActive ? "animate-pulse bg-emerald-500" : "bg-amber-500"
            )}
          />
          {streamActive ? "Live" : canStream ? "Paused" : "Idle"}
          <span className="tabular-nums">{filteredLogs.length} lines</span>
        </span>

        {containers.length > 1 && (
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
            className="sm:w-44"
          />
        )}

        <FilterBar
          size="sm"
          searchLabel="Search logs"
          search={searchQuery}
          onSearch={setSearchQuery}
          className="flex-1"
        />

        <Segmented
          size="sm"
          label="Log level"
          options={LOG_LEVELS}
          value={levelFilter}
          onChange={setLevelFilter}
          className="max-sm:order-last max-sm:w-full"
        />

        <Button
          size="sm"
          variant="outline"
          disabled={!canStream}
          onClick={() => setIsStreaming((previous) => !previous)}
          title={
            canStream
              ? isStreaming
                ? "Pause updates"
                : "Resume updates"
              : "Service is not running"
          }
        >
          {streamActive ? <PauseIcon /> : <PlayIcon />}
          {streamActive ? "Pause" : "Resume"}
        </Button>

        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button
                size="icon-sm"
                variant="ghost"
                className="text-muted-foreground"
                title="More actions"
                aria-label="More actions for the log"
              />
            }
          >
            {copied ? (
              <CheckIcon className="text-emerald-500" />
            ) : (
              <DotsThreeIcon weight="bold" />
            )}
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            <DropdownMenuItem
              onClick={() => setAutoScroll((previous) => !previous)}
            >
              <ArrowDownIcon className="size-3.5" />
              {autoScroll ? "Stop auto-scroll" : "Auto-scroll"}
            </DropdownMenuItem>
            <DropdownMenuItem
              onClick={copyLogs}
              disabled={filteredLogs.length === 0}
            >
              <CopyIcon className="size-3.5" />
              Copy logs
            </DropdownMenuItem>
            <DropdownMenuItem
              onClick={downloadLogs}
              disabled={filteredLogs.length === 0}
            >
              <DownloadSimpleIcon className="size-3.5" />
              Download logs
            </DropdownMenuItem>
            <DropdownMenuItem onClick={clearLogs}>
              <TrashIcon className="size-3.5" />
              Clear log
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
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

                  <span className="min-w-0 wrap-anywhere max-sm:basis-full">
                    {entry.message}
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

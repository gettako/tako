import { stripTerminalCodes } from "@/lib/terminal-codes"

export type ServiceLogLevel = "info" | "warn" | "error"

export interface ServiceLogEntry {
  /** RFC 3339 as Docker writes it, or empty. */
  timestamp: string
  level: ServiceLogLevel
  message: string
}

const TIMESTAMP = /^(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d+Z) ?([^]*)$/

/** Parses `docker logs --timestamps` output. Stdout and stderr come one after the other. */
export function parseServiceLogs(raw: string): ServiceLogEntry[] {
  return stripTerminalCodes(raw)
    .split(/\r?\n/)
    .filter((line) => line.trim())
    .map((line): ServiceLogEntry => {
      const [, timestamp = "", message = line] = line.match(TIMESTAMP) ?? []
      return {
        timestamp,
        level: /error|failed|fatal|panic|exception/i.test(message)
          ? "error"
          : /warn/i.test(message)
            ? "warn"
            : "info",
        message,
      }
    })
    .sort((a, b) =>
      a.timestamp < b.timestamp ? -1 : a.timestamp > b.timestamp ? 1 : 0
    )
}

/** "2026-12-22 18:03:07" in local time. */
export function formatLogTime(timestamp: string): string {
  const date = new Date(timestamp)
  return Number.isNaN(date.getTime()) ? "" : date.toLocaleString("sv-SE")
}

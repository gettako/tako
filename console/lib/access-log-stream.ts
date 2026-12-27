import type { ApiAccessLog } from "@/lib/api"
import type { HttpTrafficEvent } from "@/types/platform"

const MAX_SEEN = 1000

/**
 * Traefik access log lines carry no unique id, so a line is identified by the
 * fields that make it distinct. The server timestamp is part of the key, which
 * means polling the same line twice never produces a second event.
 */
export function accessLogKey(raw: ApiAccessLog): string {
  return [
    raw.nodeId ?? "",
    raw.timestamp,
    raw.clientIp,
    raw.method,
    raw.host ?? "",
    raw.path,
    raw.statusCode,
    raw.durationMs,
  ].join("|")
}

/**
 * Keeps the keys already shown and returns only the events that are new,
 * oldest first. The seen set is bounded so a long session does not grow it.
 */
export function takeNewEvents(
  seen: Set<string>,
  rows: ApiAccessLog[]
): HttpTrafficEvent[] {
  const fresh: HttpTrafficEvent[] = []
  for (const raw of rows) {
    const key = accessLogKey(raw)
    if (seen.has(key)) continue
    seen.add(key)
    fresh.push({
      id: key,
      timestamp: raw.timestamp,
      clientIp: raw.clientIp,
      method: raw.method,
      path: raw.path,
      statusCode: raw.statusCode,
      durationMs: raw.durationMs,
      routerName: raw.routerName,
      serviceName: raw.serviceName,
      nodeId: raw.nodeId ?? "",
      nodeName: raw.nodeName,
      host: raw.host,
      country: raw.country,
      fugu: raw.fugu,
    })
  }
  if (seen.size > MAX_SEEN) {
    const keep = Array.from(seen).slice(seen.size - MAX_SEEN / 2)
    seen.clear()
    for (const key of keep) seen.add(key)
  }
  return fresh.sort((a, b) => Date.parse(a.timestamp) - Date.parse(b.timestamp))
}

/**
 * The requests of a second that the map shows. More would only blur it, so attacks are chosen
 * first. They come last, because pulses at one node cover each other.
 */
export function pickForMap(
  events: HttpTrafficEvent[],
  max = 4
): HttpTrafficEvent[] {
  const attacks = events.filter((ev) => ev.fugu)
  const others = events.filter((ev) => !ev.fugu)
  return [...others, ...attacks].slice(-max)
}

/** Red is for attacks alone, also for one that may be. */
export function pulseColor({
  fugu,
  statusCode,
}: Pick<HttpTrafficEvent, "fugu" | "statusCode">): string {
  if (fugu) return "var(--tk-danger)"
  if (statusCode >= 400) return "var(--tk-warn)"
  if (statusCode >= 300) return "var(--tk-fg-muted)"
  return "var(--tk-ok)"
}

function inWindow(events: HttpTrafficEvent[], now: number, windowMs: number) {
  return events.filter((ev) => {
    const at = Date.parse(ev.timestamp)
    return Number.isFinite(at) && now - at <= windowMs && at <= now + 5000
  })
}

/** 95th percentile response time of the requests in the window, or null. */
export function p95DurationMs(
  events: HttpTrafficEvent[],
  now: number,
  windowMs = 60_000
): number | null {
  const durations = inWindow(events, now, windowMs)
    .map((ev) => ev.durationMs)
    .sort((a, b) => a - b)
  if (durations.length === 0) return null
  const index = Math.min(
    durations.length - 1,
    Math.ceil(durations.length * 0.95) - 1
  )
  return Math.round(durations[index] * 10) / 10
}

/** Requests per second over the window, from real log timestamps, or null. */
export function requestsPerSecond(
  events: HttpTrafficEvent[],
  now: number,
  windowMs = 60_000
): number | null {
  const count = inWindow(events, now, windowMs).length
  if (count === 0) return null
  return Math.round((count / (windowMs / 1000)) * 10) / 10
}

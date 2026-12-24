import type { HealthChange, HealthState } from "@/types/platform"

export const HEALTH_META: Record<
  HealthState,
  { label: string; dotClass: string }
> = {
  running: { label: "Running", dotClass: "bg-emerald-500" },
  restarting: { label: "Restarting", dotClass: "bg-amber-500" },
  unhealthy: { label: "Unhealthy", dotClass: "bg-amber-500" },
  down: { label: "Down", dotClass: "bg-destructive" },
  stopped: { label: "Stopped", dotClass: "bg-muted-foreground" },
  deploying: { label: "Deploying", dotClass: "bg-muted-foreground/50" },
  maintenance: { label: "Maintenance", dotClass: "bg-sky-500" },
  unknown: { label: "Unknown", dotClass: "bg-border" },
}

// From bad to worst.
const TROUBLE: HealthState[] = ["unhealthy", "restarting", "down"]

export function isTrouble(state: HealthState): boolean {
  return TROUBLE.includes(state)
}

export interface HealthSlot {
  from: number
  until: number
  /** How long each state lasted in the slot, trouble first and then the longest. Empty without data. */
  spans: { state: HealthState; ms: number }[]
}

/**
 * Splits the time between from and now into equal slots. The first span of a slot gives its color,
 * so a short outage is never hidden by the hours around it.
 */
export function healthSlots(
  changes: HealthChange[],
  from: number,
  now: number,
  count: number
): HealthSlot[] {
  const size = (now - from) / count
  return Array.from({ length: count }, (_, slot) => {
    const start = from + slot * size
    const until = start + size
    const lasted = new Map<HealthState, number>()
    changes.forEach((change, i) => {
      const next = changes[i + 1]
      const ms =
        Math.min(until, next ? Date.parse(next.at) : now) -
        Math.max(start, Date.parse(change.at))
      if (ms > 0) lasted.set(change.state, (lasted.get(change.state) ?? 0) + ms)
    })
    // Down is last in TROUBLE and the worst; a state that is no trouble gets -1.
    const spans = [...lasted]
      .map(([state, ms]) => ({ state, ms }))
      .sort(
        (a, b) =>
          TROUBLE.indexOf(b.state) - TROUBLE.indexOf(a.state) || b.ms - a.ms
      )
    return { from: start, until, spans }
  })
}

/** "Down 4m, Running 56m", or "No data". */
export function describeSlot({ spans }: HealthSlot): string {
  return (
    spans
      .map(({ state, ms }) => `${HEALTH_META[state].label} ${formatSpan(ms)}`)
      .join(", ") || "No data"
  )
}

/** "42s", "5m", "3h 20m", "2d 4h". */
export function formatSpan(ms: number): string {
  const seconds = Math.max(0, Math.round(ms / 1000))
  if (seconds < 60) return `${seconds}s`
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return `${minutes}m`
  const hours = Math.floor(minutes / 60)
  const [big, small] =
    hours < 24
      ? [`${hours}h`, minutes % 60 && `${minutes % 60}m`]
      : [`${Math.floor(hours / 24)}d`, hours % 24 && `${hours % 24}h`]
  return small ? `${big} ${small}` : big
}

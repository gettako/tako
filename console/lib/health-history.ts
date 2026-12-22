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

const TROUBLE: HealthState[] = ["restarting", "unhealthy", "down"]

export function isTrouble(state: HealthState): boolean {
  return TROUBLE.includes(state)
}

export interface HealthSegment {
  state: HealthState
  /** Percent of the period. */
  left: number
  width: number
}

/** The part of the changes, oldest first, that falls between from and now. */
export function healthSegments(
  changes: HealthChange[],
  from: number,
  now: number
): HealthSegment[] {
  const percent = (ms: number) => (ms / (now - from)) * 100
  return changes.flatMap((change, i) => {
    const start = Math.max(from, Date.parse(change.at))
    const next = changes[i + 1]
    const end = next ? Date.parse(next.at) : now
    if (end <= start) return []
    return [
      {
        state: change.state,
        left: percent(start - from),
        width: percent(end - start),
      },
    ]
  })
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

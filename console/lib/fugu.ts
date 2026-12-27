import type { ClusterNode } from "@/types/platform"
import type {
  FuguEvent,
  FuguExclusion,
  FuguSettings,
} from "@/services/fugu.service"

const EVENT_LABELS: Record<string, { label: string; refused?: boolean }> = {
  blocked: { label: "Blocked", refused: true },
  would_block: { label: "Would be blocked" },
  banned: { label: "Address banned", refused: true },
  would_ban: { label: "Address would be banned" },
  engine_timeout_blocked: { label: "Refused, check timed out", refused: true },
  engine_timeout: { label: "Passed, check timed out" },
  engine_unavailable_blocked: {
    label: "Refused, CrowdSec not reachable",
    refused: true,
  },
  engine_unavailable: { label: "Passed, CrowdSec not reachable" },
  memory_full_blocked: { label: "Refused, Fugu was full", refused: true },
  memory_full: { label: "Passed, Fugu was full" },
  body_too_large_blocked: { label: "Refused, text too long", refused: true },
  body_too_large: { label: "Passed, text too long to check" },
  body_truncated: { label: "Passed, body checked in part" },
}

/** What happened to a request. An action this console does not know keeps its own name. */
export function describeFuguAction(action: string): {
  label: string
  refused?: boolean
} {
  return EVENT_LABELS[action] ?? { label: action }
}

/** The agent reports whole megabytes, and Fugu often needs less than one. */
export function formatMemory(mb: number): string {
  return mb < 1 ? "< 1 MB" : `${mb} MB`
}

/** The free memory Fugu and CrowdSec need, in MB. Measured: docs/TESTING.md in gettako/fugu. */
const FUGU_MEMORY_MB = 512

/** Says when a node has too little free memory for Fugu. A node that never reported any gets none. */
export function memoryWarning({
  totalMemoryGb,
  memoryPercent,
}: Pick<ClusterNode, "totalMemoryGb" | "memoryPercent">): string | undefined {
  if (!totalMemoryGb || !memoryPercent) return undefined
  const free = Math.round(totalMemoryGb * 1024 * (1 - memoryPercent / 100))
  if (free >= FUGU_MEMORY_MB) return undefined
  return `This node has ${free} MB of memory free, and Fugu needs at least ${FUGU_MEMORY_MB} MB. Your services may run out of memory.`
}

/** "30m" as "30 minutes". */
export function describeBan(ban: string): string {
  if (!ban) return "Never"
  const amount = parseInt(ban, 10)
  const unit = ban.endsWith("h") ? "hour" : "minute"
  return `${amount} ${unit}${amount === 1 ? "" : "s"}`
}

/** The choices for a ban, with the current one if it was set to something else through the API. */
export function banOptions(current: string): { id: string; label: string }[] {
  const usual = ["", "30m", "4h"]
  const all = usual.includes(current) ? usual : [...usual, current]
  return all.map((id) => ({ id, label: describeBan(id) }))
}

/** One address or network per line; commas and spaces also separate them. */
export function parseAllowList(text: string): string[] {
  return [...new Set(text.split(/[\s,]+/).filter(Boolean))]
}

/** Whether a rule is already off for this path, also through an entry for all paths below it. */
export function isExcluded(
  exclusions: FuguExclusion[],
  path: string,
  rule: string
): boolean {
  return exclusions.some(
    (e) =>
      e.rule === rule &&
      (e.path === path ||
        (e.path.endsWith("/*") && path.startsWith(e.path.slice(0, -1))))
  )
}

/** The rules of an event that still apply to its path. */
export function activeRules(
  event: FuguEvent,
  exclusions: FuguExclusion[]
): string[] {
  const names = new Set(event.rules.map((rule) => rule.name))
  return [...names].filter((name) => !isExcluded(exclusions, event.path, name))
}

/** The settings alone, as the server wants them back. */
export function fuguSettings(from: FuguSettings): FuguSettings {
  const { mode, profile, failClosed, ban, allow, exclusions } = from
  return { mode, profile, failClosed, ban, allow, exclusions }
}

/** The settings with these rules off for a path, or null when they are already. */
export function withoutRules(
  from: FuguSettings,
  path: string,
  rules: string[]
): FuguSettings | null {
  const added = rules
    .filter((rule) => !isExcluded(from.exclusions, path, rule))
    .map((rule) => ({ path, rule }))
  return added.length === 0
    ? null
    : { ...fuguSettings(from), exclusions: [...from.exclusions, ...added] }
}

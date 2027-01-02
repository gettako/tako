import { formatDate } from "@/lib/adapters"
import { formatSpan } from "@/lib/health-history"
import type { ClusterNode } from "@/types/platform"
import type {
  FuguEvent,
  FuguExclusion,
  FuguHealth,
  FuguHour,
  FuguImpact,
  FuguMode,
  FuguNode,
  FuguProfile,
  FuguRule,
  FuguSettings,
  FuguTest,
  ServiceFugu,
  SkippedRule,
} from "@/services/fugu.service"

export const FUGU_PROFILES = {
  standard: {
    label: "Standard",
    hint: "Blocks attacks on known software vulnerabilities. Ordinary SQL injection and cross-site scripting can still pass.",
  },
  strict: {
    label: "Strict",
    hint: "Adds OWASP rules for SQL injection and cross-site scripting. It uses more CPU and can block legitimate requests.",
  },
} satisfies Record<FuguProfile, { label: string; hint: string }>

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

export type FuguVerdict = "banned" | "blocked" | "allowed"

/** What an action means for the request. The rest of the action says why. */
export function fuguVerdict(action: string): FuguVerdict {
  if (action === "banned") return "banned"
  return describeFuguAction(action).refused ? "blocked" : "allowed"
}

/** The colour of a verdict, the same on all pages. */
export const VERDICT_FILL: Record<FuguVerdict, string> = {
  banned: "bg-destructive",
  blocked: "bg-[var(--tk-warn-fill)]",
  allowed: "bg-muted-foreground",
}

/** The groups of the OWASP Core Rule Set, by the first digits of a rule. */
const ATTACKS: Record<string, string> = {
  "911": "Method not allowed",
  "913": "Scanner",
  "920": "Malformed request",
  "921": "Protocol attack",
  "922": "Malformed upload",
  "930": "Reading files of the server",
  "931": "Loading a remote file",
  "932": "RCE",
  "933": "PHP injection",
  "934": "Code injection",
  "941": "XSS",
  "942": "SQLi",
  "943": "Session fixation",
  "944": "Java attack",
}

/** Whether a rule is one of the operator. It is no rule of CrowdSec. */
export const isOwnRule = (name: string): boolean => name.startsWith("fugu:")

/** What a rule looks for, when its name says so. */
export function describeRule(name: string): string | undefined {
  if (isOwnRule(name)) return "Your rule"
  const id = /^native_rule:(\d{3})\d{3}$/.exec(name)?.[1]
  if (id) return ATTACKS[id]
  if (!name.startsWith("crowdsecurity/vpatch-")) return undefined
  const cve = /CVE-\d+-\d+/i.exec(name)?.[0].toUpperCase()
  return cve ?? "Virtual patch"
}

/** The kinds of attack in a request, each once. A rule this console does not know keeps its own name. */
export function attackKinds(rules: FuguEvent["rules"]): string[] {
  const known = rules.flatMap((rule) => describeRule(rule.name) ?? [])
  const names = known.length > 0 ? known : rules.map((rule) => rule.name)
  return [...new Set(names)]
}

const compact = new Intl.NumberFormat("en", { notation: "compact" })

/** How often an attack came, such as "38× in 4m" or "12K× in 1d". */
export function describeRepeats({
  count = 1,
  since,
  at,
}: Pick<FuguEvent, "count" | "since" | "at">): string {
  const ms = since ? Date.parse(at) - Date.parse(since) : 0
  const times = `${compact.format(count)}×`
  return count > 1 && ms >= 1000
    ? `${times} in ${formatSpan(ms).split(" ")[0]}`
    : times
}

/** What a node does while a change is on its way to it. */
export function describeApplying(
  node: Pick<FuguNode, "queued" | "removing">
): string {
  if (node.removing) return "Uninstalling, requests are checked until then..."
  return node.queued
    ? "Applying changes, the next ones wait..."
    : "Applying changes..."
}

const HEALTH: Record<FuguHealth, string> = {
  running: "Running",
  degraded: "Degraded",
  engine_down: "CrowdSec down",
  down: "Fugu down",
}

/** How Fugu does, and since when if something is wrong: "CrowdSec down for 12m". */
export function describeHealth(
  { health = "running", healthSince }: FuguNode,
  now: Date
): string {
  const label = HEALTH[health]
  return health === "running" || !healthSince
    ? label
    : `${label} for ${formatSpan(now.getTime() - Date.parse(healthSince))}`
}

/** What trouble on the node means for a service. */
export function describeProtection(
  { mode, failClosed, node }: ServiceFugu,
  now: Date
): string | undefined {
  if (!node.installed) {
    return "Requests are not checked, because this node has no Fugu."
  }
  const { health = "running", error } = node
  if (health === "running") return undefined
  if (health === "degraded") {
    return error
      ? "The last change to Fugu did not work on this node."
      : "CrowdSec was down on this node a few minutes ago."
  }
  // In Monitor only Fugu itself stands between a visitor and the service.
  const refused = failClosed && (health === "down" || mode === "block")
  return `${describeHealth(node, now)}. Requests are ${refused ? "refused" : "not checked"}.`
}

const HOUR = 3_600_000

/** Every hour of the last days, up to and with the current one. */
export function fillHours(
  hours: FuguHour[],
  days: number,
  now: Date
): { at: Date; blocked: number; banned: number; passed: number }[] {
  const known = new Map(hours.map((hour) => [Date.parse(hour.at), hour]))
  const first = Math.floor(now.getTime() / HOUR) - days * 24 + 1
  return Array.from({ length: days * 24 }, (_, i) => {
    const at = (first + i) * HOUR
    const { stopped = 0, banned = 0, passed = 0 } = known.get(at) ?? {}
    return { at: new Date(at), blocked: stopped - banned, banned, passed }
  })
}

/** The next round number, for the top of an axis: 1, 2, 5, 10, 20, 50, ... */
export function axisTop(max: number): number {
  if (max <= 1) return 1
  const power = 10 ** Math.floor(Math.log10(max))
  return [1, 2, 5, 10].map((step) => step * power).find((n) => n >= max)!
}

export const eventUrl = (event: FuguEvent): string =>
  `${event.host}${event.path}${event.query ? `?${event.query}` : ""}`

/** An address as a person reads it. What is no valid text stays encoded. */
export function readableUrl(url: string): string {
  const query = url.indexOf("?")
  const spaced =
    query < 0
      ? url
      : url.slice(0, query) + url.slice(query).replaceAll("+", " ")
  return spaced.replace(/(?:%[0-9a-f]{2})+/gi, (part) => {
    try {
      return decodeURIComponent(part)
    } catch {
      return part
    }
  })
}

export interface RequestPart {
  /** Of a query parameter. */
  name?: string
  value: string
  /** A rule matched in here. */
  matched: boolean
}

/** A request in readable parts, with those that a rule matched in marked. */
export function requestParts(event: FuguEvent): {
  path: RequestPart
  query: RequestPart[]
  userAgent?: RequestPart
  /** Fields that matched and that Fugu keeps no content of, such as those of a body. */
  unseen: string[]
} {
  const seen = new Set<string>()
  const fields = [...new Set(event.rules.flatMap((rule) => rule.variables))]
  const has = (test: (field: string) => boolean) => {
    const found = fields.filter(test)
    found.forEach((field) => seen.add(field))
    return found.length > 0
  }
  const whole = has((f) => /^REQUEST_(URI(_RAW)?|LINE)$/.test(f))
  const path = has((f) => /^REQUEST_(FILENAME|BASENAME)$/.test(f))
  const wholeQuery = has((f) => f === "QUERY_STRING")
  const query = (event.query ?? "")
    .split("&")
    .filter(Boolean)
    .map((pair) => {
      const at = pair.indexOf("=")
      const read = (text: string) => readableUrl(`?${text}`).slice(1)
      const name = read(at < 0 ? pair : pair.slice(0, at))
      const matched = has((f) => {
        const [collection, ...rest] = f.split(".")
        return (
          /^ARGS(_GET)?(_NAMES)?$/.test(collection) &&
          rest.join(".").toLowerCase() === name.toLowerCase()
        )
      })
      return {
        name,
        value: at < 0 ? "" : read(pair.slice(at + 1)),
        matched: matched || whole || wholeQuery,
      }
    })
  const agent = has((f) => f.toLowerCase() === "request_headers.user-agent")
  return {
    path: { value: readableUrl(event.path), matched: whole || path },
    query,
    userAgent: event.userAgent
      ? { value: event.userAgent, matched: agent }
      : undefined,
    unseen: fields.filter((field) => !seen.has(field)),
  }
}

/** The profile a request was caught by. Only Strict has the rules of OWASP. */
export function matchedProfile(rules: FuguRule[]): string | undefined {
  if (rules.some(({ name }) => name.startsWith("native_rule:9"))) {
    return FUGU_PROFILES.strict.label
  }
  return rules.some(({ name }) => name.startsWith("crowdsecurity/"))
    ? FUGU_PROFILES.standard.label
    : undefined
}

/** An event for an abuse report or research. */
export function fuguReport(event: FuguEvent): string {
  return JSON.stringify(
    {
      id: event.id,
      time: event.at,
      result: describeFuguAction(event.action).label,
      ip: event.clientIp,
      country: event.country,
      asn: event.asn,
      network: event.asOwner,
      method: event.method,
      url: eventUrl(event),
      userAgent: event.userAgent,
      rules: event.rules.map((rule) => ({
        name: rule.name,
        attack: describeRule(rule.name),
        fields: rule.variables,
      })),
    },
    null,
    2
  )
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

/** The choices for how long events are kept, with the current one if it is another. */
export function retentionOptions(
  current: number
): { value: string; label: string }[] {
  const days = [...new Set([1, 3, 7, 14, 30, 90, current])]
  return days
    .sort((a, b) => a - b)
    .map((n) => ({
      value: String(n),
      label: n === 1 ? "1 day" : `${n} days`,
    }))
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

/** What the checks of the last hour added to a request. */
export function describeChecks({
  count,
  p50Ms,
  p95Ms,
}: NonNullable<ServiceFugu["checks"]>): string {
  // The last group of Fugu also holds what was slower.
  const upTo = (ms: number) => `up to ${ms} ms${ms >= 250 ? " or more" : ""}`
  return `${count.toLocaleString("en")} ${count === 1 ? "check" : "checks"} in the last hour: half took ${upTo(p50Ms)}, 95% ${upTo(p95Ms)}.`
}

/** How long a rule can last, in minutes. */
export const MANUAL_BANS: { value: string; label: string }[] = [
  { value: "60", label: "1 hour" },
  { value: "1440", label: "1 day" },
  { value: "10080", label: "7 days" },
  { value: "43200", label: "30 days" },
  { value: "0", label: "Permanent" },
]

/** One entry per line, as they may have spaces. */
export function parseLines(text: string): string[] {
  const lines = text.split("\n").map((line) => line.trim())
  return [...new Set(lines.filter(Boolean))]
}

/** The fields a rule can be skipped in: all that it matched, or none when it matched more than fields. */
export function skippableFields({ variables }: FuguRule): string[] {
  const isField = (v: string) =>
    /^[A-Z_]+\.[\w.[\]-]{1,64}$/.test(v) && !v.includes("_NAMES.")
  return variables.every(isField) ? [...new Set(variables)] : []
}

/** Whether a rule is already off for this path, also through an entry for all paths below it. */
export function isExcluded(
  exclusions: FuguExclusion[],
  path: string,
  rule: string,
  field?: string
): boolean {
  return exclusions.some(
    (e) =>
      e.rule === rule &&
      (!e.field || e.field === field) &&
      (e.path === path ||
        (e.path.endsWith("/*") && path.startsWith(e.path.slice(0, -1))))
  )
}

/** The rules of an event that still apply to it. */
export function activeRules(
  event: FuguEvent,
  exclusions: FuguExclusion[]
): FuguRule[] {
  const isOff = (rule: FuguRule) => {
    const off = (field?: string) =>
      isExcluded(exclusions, event.path, rule.name, field)
    const fields = skippableFields(rule)
    return off() || (fields.length > 0 && fields.every(off))
  }
  const fieldsOf = new Map<string, string[]>()
  for (const { name, variables } of event.rules) {
    fieldsOf.set(name, [...(fieldsOf.get(name) ?? []), ...variables])
  }
  return [...fieldsOf]
    .map(([name, variables]) => ({ name, variables }))
    .filter((rule) => !isOff(rule))
}

/** The settings alone, as the server wants them back. */
export function fuguSettings(from: FuguSettings): FuguSettings {
  const { mode, profile, failClosed, ban, exclusions } = from
  return { mode, profile, failClosed, ban, exclusions }
}

/** The settings with these rules off for a path, or null when they are already. */
export function withoutRules(
  from: FuguSettings,
  path: string,
  rules: SkippedRule[]
): FuguSettings | null {
  const added = rules
    .filter(
      ({ rule, field }) => !isExcluded(from.exclusions, path, rule, field)
    )
    .map((skip) => ({ path, ...skip }))
  return added.length === 0
    ? null
    : { ...fuguSettings(from), exclusions: [...from.exclusions, ...added] }
}

export const FUGU_MODES: { id: FuguMode; label: string; hint: string }[] = [
  { id: "off", label: "Off", hint: "Requests are not checked." },
  {
    id: "monitor",
    label: "Monitor",
    hint: "All requests pass. Caught Requests shows what Block would stop.",
  },
  { id: "block", label: "Block", hint: "Attacks get a 403 error page." },
]

/** What Block or Strict would have refused, in a sentence or two. */
export function describeImpact({
  of,
  since,
  until,
  requests,
  addresses,
}: FuguImpact): string {
  if (!since) {
    return "For 7 days, Strict checks the requests too and only notes what it would refuse. Standard goes on protecting the service. CrowdSec needs more memory and CPU meanwhile."
  }
  const many = (n: number, one: string, more: string) =>
    `${n.toLocaleString("en")} ${n === 1 ? one : more}`
  const what =
    requests === 0
      ? "nothing"
      : `${many(requests, "request", "requests")} from ${many(addresses, "address", "addresses")}`
  const found = `${of === "block" ? "Block" : "Strict"} would have refused ${what} since ${formatDate(since)}.`
  if (of === "block") return found
  return `${found} ${until ? `The trial ends on ${formatDate(until)}.` : "The trial is over."}`
}

/** Whether a service is protected, in one sentence. */
export function describeFuguTest(test: FuguTest): {
  ok: boolean
  text: string
} {
  const count = (result: string) =>
    test.samples.filter((sample) => sample.result === result).length
  const missed = count("missed")
  if (missed > 0) {
    return {
      ok: false,
      text: `Fugu did not catch ${missed === test.samples.length ? "any" : missed} of the ${test.samples.length} sample attacks on ${test.domain}.`,
    }
  }
  if (count("untested") > 0) {
    return {
      ok: false,
      text: `Not every sample attack on ${test.domain} got to the check.`,
    }
  }
  if (test.domainProblem) {
    return {
      ok: false,
      text: `Fugu works on this node, but ${test.domain} may lead elsewhere. ${test.domainProblem}.`,
    }
  }
  if (count("caught") > 0) {
    return {
      ok: test.mode === "monitor",
      text: `Fugu sees attacks on ${test.domain} and lets them in${test.mode === "monitor" ? ", because the mode is Monitor" : ""}.`,
    }
  }
  return { ok: true, text: `Fugu blocks attacks on ${test.domain}.` }
}

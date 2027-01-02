import type { FuguOwnRule } from "@/services/fugu.service"
import {
  mainLogoUrl,
  statusPageLogoUrl,
  type FuguPeriod,
  type StatusPage,
  type TakoProStatus,
} from "@/services/tako-pro.service"

const day = (value: string | Date, options?: Intl.DateTimeFormatOptions) =>
  new Date(value).toLocaleDateString("en-GB", {
    day: "numeric",
    month: "long",
    year: "numeric",
    timeZone: "UTC",
    ...options,
  })

const DAY = 24 * 60 * 60 * 1000

/** "8 to 14 March 2027" or "March 2027". */
export function describePeriod({ first, end }: FuguPeriod): string {
  const last = new Date(new Date(end).getTime() - DAY)
  if (last.getTime() - new Date(first).getTime() > 7 * DAY) {
    return day(first, { day: undefined })
  }
  const [from, to] = [day(first).split(" "), day(last).split(" ")]
  const same = from[2] !== to[2] ? 3 : from[1] !== to[1] ? 2 : 1
  return `${from.slice(0, same).join(" ")} to ${to.join(" ")}`
}

/** "22 minutes" or "1 day 3 hours", in the words of the PDF. */
export function describeDowntime(seconds: number): string {
  if (seconds === 0) return "None"
  const part = (n: number, unit: string) =>
    n > 0 ? [`${n} ${unit}${n === 1 ? "" : "s"}`] : []
  const minutes = Math.floor(seconds / 60)
  const [days, hours] = [Math.floor(minutes / 1440), Math.floor(minutes / 60)]
  const parts = [
    ...part(days, "day"),
    ...part(hours % 24, "hour"),
    ...(days > 0 ? [] : part(minutes % 60, "minute")),
  ]
  return parts.join(" ") || "Less than a minute"
}

const page = (path: string, installationId: string) =>
  `https://lic.gettako.dev/${path}?installation=${encodeURIComponent(installationId)}`

/** The page where a license for this installation is ordered. */
export const orderUrl = (installationId: string) =>
  page("order", installationId)

/** The form that starts a trial of 14 days. */
export const trialUrl = (installationId: string) =>
  page("trial", installationId)

const PLANS: Record<string, string> = { pro: "Pro", business: "Business" }

export interface LicenseFacts {
  plan: string
  dateLabel: string
  date: string
  nodes: string
  /** The end is near or past. */
  warn: boolean
  /** Pro stops right after the last day, as with a trial. Tako Pro does not say which license is one. */
  hasNoGrace: boolean
  /** What the end or too many nodes mean. */
  notes: string[]
}

/** The figures of a license that counts or did, none for one that never counted or was revoked. */
export function describeLicense(
  status: TakoProStatus,
  now = new Date()
): LicenseFacts | undefined {
  const { phase, expiresAt, nodesInUse: used, maxNodes: max = 0 } = status
  if (!expiresAt || !["active", "grace", "ended"].includes(phase)) return
  const over = phase !== "active"
  const end = new Date(expiresAt).getTime() + DAY
  const hasNoGrace =
    status.until !== undefined && new Date(status.until).getTime() <= end
  const left = end - now.getTime()
  // A trial has 14 days, so a month before the end would be all of it.
  const soon = over || left <= (hasNoGrace ? 7 : 30) * DAY
  const notes: string[] = []
  if (phase === "ended") {
    notes.push(
      "There are no new reports, but the old ones can still be read. Your status pages, rules and settings are kept and work again with a license."
    )
  } else if (soon && hasNoGrace) {
    const days = Math.ceil(left / DAY)
    notes.push(
      `Tako Pro ends in ${days > 1 ? `${days} days` : "less than a day"}. Reports, status pages, shared bans and rules on countries and networks stop then. All other protection stays.`
    )
  } else if (phase === "grace" && status.until) {
    const last = new Date(new Date(status.until).getTime() - DAY)
    notes.push(`Reports and alerts go on until ${day(last)}.`)
  }
  // The nodes are never enforced.
  if (phase !== "ended" && used > max) {
    notes.push(
      "More nodes are in use than licensed. Everything keeps working. Please add them at your next renewal."
    )
  }
  return {
    plan: PLANS[status.plan ?? ""] ?? status.plan ?? "Pro",
    dateLabel: over ? "Ended On" : soon ? "Ends On" : "Valid Until",
    date: day(expiresAt, { month: "short" }),
    nodes: `${used} of ${max}`,
    warn: soon,
    hasNoGrace,
    notes,
  }
}

/** What the end of a license stopped here, one line for each kind. What did not load yet is left out. */
export function describeStopped({
  pages = 0,
  mailings = 0,
  rules = [],
  sharesBans = false,
}: {
  pages?: number
  mailings?: number
  rules?: Pick<FuguOwnRule, "action" | "enabled" | "any">[]
  sharesBans?: boolean
}): string[] {
  const needsPro = (is: string) => is === "country" || is === "asn"
  // A group without a country or network still counts, and then the rule does too.
  const idle = rules.filter(
    ({ action, enabled, any }) =>
      enabled &&
      action === "deny" &&
      any.every((all) => all.some(({ is }) => needsPro(is)))
  ).length
  const line = (n: number, one: string, more: string) =>
    n > 0 ? [`${n} ${n === 1 ? one : more}`] : []
  return [
    ...line(pages, "status page is offline.", "status pages are offline."),
    ...line(
      mailings,
      "report is no longer sent by email.",
      "reports are no longer sent by email."
    ),
    ...line(
      idle,
      "rule on countries or networks stops nobody.",
      "rules on countries or networks stop nobody."
    ),
    ...(sharesBans ? ["Services no longer share their bans."] : []),
  ]
}

/** What every Tako Pro has that sends no list. A feature that is newer does not belong here. */
const BEFORE_THE_LIST: readonly string[] = [
  "reports",
  "report-mail",
  "review",
  "status-pages",
  "announcements",
  "network-rules",
]

export type TakoProFeature =
  | "reports"
  | "report-mail"
  | "report-year"
  | "review"
  | "status-pages"
  | "announcements"
  | "announcement-markdown"
  | "network-rules"
  | "slow-alerts"
  | "brand"
  | "page-password"

/** Whether Tako Pro can do this now. */
export function hasFeature(
  status: TakoProStatus | undefined,
  feature: TakoProFeature
): boolean {
  if (!status?.pro) return false
  const features: readonly string[] = status.features ?? BEFORE_THE_LIST
  return features.includes(feature)
}

/** Also true after the end of a license, when what is there can still be read. */
export const canOpenFeature = (
  status: TakoProStatus | undefined,
  feature: TakoProFeature
): boolean =>
  hasFeature(status, feature) ||
  Boolean(
    status?.licenseId &&
    !status.pro &&
    (status.features ?? BEFORE_THE_LIST.includes(feature))
  )

export interface Brand {
  name: string
  /** An address, empty without a logo. */
  logo: string
}

/** What a status page shows when it has no name or logo of its own. */
export const mainBrand = (status: TakoProStatus | undefined): Brand =>
  hasFeature(status, "brand") && status?.reportName
    ? {
        name: status.reportName,
        logo: status.logo ? mainLogoUrl(status.logo) : "",
      }
    : { name: "", logo: "" }

/** The name of a page as visitors read it. */
export const pageName = (page: StatusPage, main: Brand) =>
  page.name || main.name || page.domain

export const pageLogo = (page: StatusPage) =>
  page.hasLogo ? statusPageLogoUrl(page.id) : ""

/** Spreads JSON over several lines. Other text stays as it is. */
export function prettyJson(text: string) {
  try {
    return JSON.stringify(JSON.parse(text), null, 2)
  } catch {
    return text
  }
}

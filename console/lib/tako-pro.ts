import type { FuguPeriod, TakoProStatus } from "@/services/tako-pro.service"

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

export const LICENCE_EMAIL = "license@octopy.dev"

/** Opens an email that the person completes and sends. */
export function trialRequestUrl(installationId: string): string {
  const body = [
    "Hello,",
    "",
    "I would like to try Tako Pro for 14 days.",
    "",
    `Installation ID: ${installationId}`,
    "Name or organisation:",
    "Number of nodes:",
    "What I would like to try:",
  ].join("\r\n")
  return `mailto:${LICENCE_EMAIL}?subject=${encodeURIComponent("Tako Pro trial request")}&body=${encodeURIComponent(body)}`
}

const PLANS: Record<string, string> = { pro: "Pro", business: "Business" }

/** What the licence means today. */
export function describeLicence(
  status: TakoProStatus,
  now = new Date()
): { text: string; warn?: boolean } {
  const { phase, expiresAt } = status
  const plan = PLANS[status.plan ?? ""] ?? status.plan ?? "Pro"
  if (phase === "invalid" || phase === "revoked") {
    return {
      text: status.error || "The licence was revoked.",
      warn: true,
    }
  }
  if (phase === "none" || !expiresAt) {
    return { text: status.error || "No licence yet", warn: !!status.error }
  }
  if (phase === "ended") {
    return {
      text: `${plan} ended on ${day(expiresAt)}. Old reports stay, and Fugu still protects your services.`,
      warn: true,
    }
  }
  if (phase === "grace" && status.until) {
    const last = new Date(new Date(status.until).getTime() - DAY)
    return {
      text: `${plan} ended on ${day(expiresAt)}. Reports and alerts go on until ${day(last)}.`,
      warn: true,
    }
  }
  const left = new Date(expiresAt).getTime() + DAY - now.getTime()
  return left <= 30 * DAY
    ? { text: `${plan}, ends on ${day(expiresAt)}`, warn: true }
    : { text: `${plan}, until ${day(expiresAt)}` }
}

/** The nodes are never enforced. */
export function describeNodes({
  nodesInUse: used,
  maxNodes: max = 0,
}: TakoProStatus): string {
  const nodes = (n: number) => `${n} ${n === 1 ? "node" : "nodes"}`
  return used > max
    ? `${nodes(used)} in use, ${max} licensed. Everything keeps working. Please add them at your next renewal.`
    : `${used} of ${nodes(max)} in use`
}

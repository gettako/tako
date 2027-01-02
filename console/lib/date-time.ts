/** Dates and times in the zone of the browser. */

const MINUTE = 60_000

const pad = (n: number) => String(n).padStart(2, "0")

/** The six weeks around a month, from Monday. Always six, so that the calendar keeps its height. */
export function monthGrid(month: Date): Date[][] {
  const first = new Date(month.getFullYear(), month.getMonth(), 1)
  const before = (first.getDay() + 6) % 7
  return Array.from({ length: 6 }, (_, week) =>
    Array.from({ length: 7 }, (_, day) =>
      addDays(first, week * 7 + day - before)
    )
  )
}

export const addDays = (at: Date, days: number) =>
  new Date(at.getFullYear(), at.getMonth(), at.getDate() + days)

/** The same day of another month, or its last day when it is shorter. */
export function addMonths(at: Date, months: number): Date {
  const last = new Date(at.getFullYear(), at.getMonth() + months + 1, 0)
  const day = Math.min(at.getDate(), last.getDate())
  return new Date(last.getFullYear(), last.getMonth(), day)
}

export const isSameDay = (a: Date, b: Date) =>
  a.toDateString() === b.toDateString()

/** Minutes since midnight of a typed time, such as "9:30", "0930" or "9". */
export function parseClock(text: string): number | undefined {
  const match = /^(\d{1,2})(?:[:.]?(\d{2}))?$/.exec(text.trim())
  if (!match) return undefined
  const [hours, minutes] = [Number(match[1]), Number(match[2] ?? 0)]
  return hours < 24 && minutes < 60 ? hours * 60 + minutes : undefined
}

export const formatClock = (minutes: number) =>
  `${pad(Math.floor(minutes / 60))}:${pad(minutes % 60)}`

export const clockOf = (at: Date) => at.getHours() * 60 + at.getMinutes()

export const withClock = (day: Date, minutes: number) =>
  new Date(day.getFullYear(), day.getMonth(), day.getDate(), 0, minutes)

/** Such as "5 Jan 2027, 22:00". */
export const formatDateTime = (at: Date) =>
  `${at.toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric" })}, ${formatClock(clockOf(at))}`

/** Such as "GMT+7". It can change with the seasons, so it belongs to a moment. */
export function zoneOf(at: Date): string {
  const offset = -at.getTimezoneOffset()
  if (offset === 0) return "UTC"
  const size = Math.abs(offset)
  const minutes = size % 60 ? `:${pad(size % 60)}` : ""
  return `GMT${offset < 0 ? "-" : "+"}${Math.floor(size / 60)}${minutes}`
}

/** The start of the next hour. */
export const nextHour = (at: Date) =>
  new Date(Math.floor(at.getTime() / (60 * MINUTE) + 1) * 60 * MINUTE)

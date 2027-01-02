import type {
  Announcement,
  AnnouncementStatus,
} from "@/services/tako-pro.service"

export const ANNOUNCEMENT_STATUS: Record<AnnouncementStatus, string> = {
  investigating: "Investigating",
  fixing: "Fixing",
  fixed: "Fixed",
}

/** Whether it belongs to the past. The time is in seconds, like that of the announcement. */
export const isOver = (it: Announcement, now: number) =>
  it.maintenance
    ? it.maintenance.ends <= now
    : it.updates[0]?.status === "fixed"

const pad = (n: number) => String(n).padStart(2, "0")

const clock = (at: Date) =>
  `${pad(at.getUTCHours())}:${pad(at.getUTCMinutes())}`

const day = (at: Date) =>
  at.toLocaleDateString("en-GB", {
    day: "numeric",
    month: "long",
    year: "numeric",
    timeZone: "UTC",
  })

/** As the page writes it, such as "22:00 UTC on 5 January 2027". */
export function describeMoment(seconds: number): string {
  const at = new Date(seconds * 1000)
  return `${clock(at)} UTC on ${day(at)}`
}

/** As the page writes it, such as "22:00 to 23:00 UTC on 5 January 2027". */
export function describeWindow({
  starts,
  ends,
}: NonNullable<Announcement["maintenance"]>): string {
  const [from, to] = [new Date(starts * 1000), new Date(ends * 1000)]
  return day(from) === day(to)
    ? `${clock(from)} to ${clock(to)} UTC on ${day(to)}`
    : `${describeMoment(starts)} to ${describeMoment(ends)}`
}

/** As the page writes it, such as "Planned: 22:00 to 23:00 UTC on 5 January 2027". */
export function describeMaintenance(
  window: NonNullable<Announcement["maintenance"]>,
  now: number
): string {
  const state =
    now >= window.ends
      ? "Done"
      : now >= window.starts
        ? "In progress"
        : "Planned"
  return `${state}: ${describeWindow(window)}`
}

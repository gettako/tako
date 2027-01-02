import { API_BASE, apiDelete, apiGet, apiPost, apiPut } from "@/lib/api"
import type { AddonUpdate } from "@/services/fugu.service"

export type TakoProPhase =
  | "none"
  | "active"
  | "grace"
  | "ended"
  | "revoked"
  | "invalid"

export interface TakoProSettings {
  /** The name of the main brand, such as an agency. Before the feature `brand` only reports had it. */
  reportName: string
  weeklyOff: boolean
  /** No message when a service becomes slow. Missing from a Tako Pro that sends none. */
  slowOff?: boolean
  /** What the server tells the seller: the nodes in use, nothing but a look at the list, or nothing. */
  online: "check-in" | "file" | "off"
}

export interface TakoProStatus extends TakoProSettings {
  phase: TakoProPhase
  pro: boolean
  /** What it can do here, empty without a license. Missing from a Tako Pro before this list. */
  features?: string[]
  licenseId?: string
  plan?: string
  maxNodes?: number
  nodesInUse: number
  /** The last day of the license. */
  expiresAt?: string
  /** The first moment without Pro. */
  until?: string
  /** Why the stored license does not count. */
  error?: string
  /** The last check-in or look at the list, and why it failed. */
  checkedAt?: string
  checkError?: string
  /** The exact text of the last check-in. */
  lastSent?: string
  /** Changes with the logo of the main brand, empty without one. Missing from an older Tako Pro. */
  logo?: string
}

export interface TakoPro {
  /** Whether there is an image to install. */
  available: boolean
  installed: boolean
  applying: boolean
  error: string
  installationId: string
  /** Its own report, missing until the first one. */
  status?: TakoProStatus
  update?: AddonUpdate
}

/** A place of a service where rules seem to match honest visitors. */
export interface FuguFinding {
  serviceId: string
  service: string
  rules: string[]
  path: string
  examples: string[]
  visitors: number
  requests: number
  blocked: number
  lastDay: string
}

/** A calendar week or month in UTC. `end` is the first day after it. */
export interface FuguPeriod {
  id: string
  first: string
  end: string
}

export interface FuguCounts {
  stopped: number
  passed: number
  banned: number
}

export interface FuguReport extends FuguCounts {
  period: FuguPeriod
  project: string
  before: FuguCounts
  hasBefore: boolean
  days: FuguCounts[]
  services: (FuguCounts & { name: string })[]
  rules: {
    name: string
    n: number
    /** In words. Missing from a Tako Pro older than this console, like all below. */
    label?: string
  }[]
  /** Empty when there is nothing to say. */
  summary?: string
  /** The top five. */
  countries?: { country: string; n: number }[]
  /** How many requests have a known country. */
  located?: number
  /** Empty when nothing is known about the whole period. */
  uptime?: ServiceUptime[]
  /** False when Fugu never caught anything until then, so the report is only about the uptime. */
  hasRequests?: boolean
}

export interface ServiceUptime {
  name: string
  /** Null when nothing is known. */
  percent: number | null
  /** In seconds. */
  down: number
  /** The first day with data, unless that is the first one of the period. */
  since: string | null
}

/** The last twelve months, the present one at the end. */
export interface FuguYear {
  months: (FuguCounts & {
    period: FuguPeriod
    /** False for a month before the first count. */
    counted: boolean
  })[]
  /** As in a report. All below is missing from a Tako Pro older than this console. */
  hasRequests?: boolean
  uptime?: ServiceUptime[]
  services?: FuguReport["services"]
}

export interface FuguReports {
  weeks: FuguPeriod[]
  months: FuguPeriod[]
  projects: string[]
}

const PATH = "/fugu/pro"

export const getTakoPro = () => apiGet<TakoPro>(PATH)
export const installTakoPro = () => apiPost<TakoPro>(PATH)
export const updateTakoPro = () => apiPost<TakoPro>(`${PATH}/update`)

/** `purge` also deletes the license and the statistics. */
export const removeTakoPro = (purge: boolean) =>
  apiDelete<TakoPro>(`${PATH}?purge=${purge}`)

const saveLicense = (text: string) =>
  apiPut<TakoProStatus>(`${PATH}/api/license`, { text })

/**
 * Only the program can check a license, so this installs it first. When the license is refused, a
 * program that was not there before is removed again. What it stored earlier stays.
 */
export async function activateTakoPro(text: string) {
  let pro = await getTakoPro()
  if (pro.installed && pro.status) return saveLicense(text)

  const isNew = !pro.installed
  if (isNew) pro = await installTakoPro()
  try {
    while (!pro.status) {
      if (!pro.applying && pro.error) throw new Error(pro.error)
      await new Promise((resolve) => setTimeout(resolve, 1_000))
      pro = await getTakoPro()
      if (!pro.installed) throw new Error("Tako Pro was uninstalled meanwhile.")
    }
    return await saveLicense(text)
  } catch (error) {
    // Why it failed matters more than a failed removal. The page shows what is still installed.
    if (isNew) await removeTakoPro(false).catch(() => {})
    throw error
  }
}

/**
 * Tako Pro replaces all settings at once, so the others are read from it right before.
 * The logo is in base64. Absent, the stored one stays, and empty removes it.
 */
export async function saveTakoProSettings(
  change: Partial<TakoProSettings> & { logo?: string }
) {
  const { reportName, weeklyOff, slowOff, online } =
    await apiGet<TakoProStatus>(`${PATH}/api/status`)
  return apiPut<TakoProStatus>(`${PATH}/api/settings`, {
    reportName,
    weeklyOff,
    slowOff,
    online,
    ...change,
  })
}

/** Checks in, or loads the list, as the settings say. */
export const checkTakoPro = () =>
  apiPost<TakoProStatus>(`${PATH}/api/check`, {})

export const pasteLicenseList = (file: string) =>
  apiPut<TakoProStatus>(`${PATH}/api/file`, { file })

/** A fold of a status page. Services outside of all groups stand above them. */
export interface StatusPageGroup {
  name: string
  services: string[]
  /** Closed at first, unless one of its services is down. */
  folded?: boolean
}

/** How a status page shows a service. Both can be empty. */
export interface StatusPageLabel {
  name: string
  about: string
}

export type AnnouncementStatus = "investigating" | "fixing" | "fixed"

export interface Announcement {
  id: string
  title: string
  /** The IDs of the affected services. */
  services: string[]
  /** In seconds since 1970. Absent, it is a problem. */
  maintenance?: { starts: number; ends: number }
  /** The newest first. Only those of a problem have a status. */
  updates: {
    status?: AnnouncementStatus
    text: string
    /** Absent, visitors see the text as it is. */
    markdown?: boolean
    at: number
  }[]
}

export interface AnnouncementDraft {
  /** The ID of the page. */
  page: string
  title: string
  services: string[]
  maintenance?: Announcement["maintenance"]
  text: string
  /** Only for a Tako Pro that knows it. */
  markdown?: boolean
  /** Whether the subscribers get it by email. */
  mail: boolean
}

export interface AnnouncementUpdate {
  id: string
  status?: AnnouncementStatus
  text: string
  markdown?: boolean
  /** Ends maintenance before its time. */
  end: boolean
  mail: boolean
}

export interface StatusPage {
  id: string
  domain: string
  /** Empty to show the one of the main brand, like a page without a logo. */
  name: string
  /** The IDs of the services, in the order of the page. */
  services: string[]
  /** Missing from a Tako Pro older than this console. */
  groups?: StatusPageGroup[]
  /** By the ID of the service. */
  labels?: Record<string, StatusPageLabel>
  /** The newest first. Missing from a Tako Pro that has none. */
  announcements?: Announcement[]
  hasLogo: boolean
  /** Those who confirmed their address. */
  subscribers: number
  /** Visitors have to enter a password. Missing from a Tako Pro that knows none. */
  hasPassword?: boolean
}

export interface StatusPageDraft {
  /** Empty for a new page. */
  id: string
  domain: string
  name: string
  services: string[]
  groups: StatusPageGroup[]
  /** Absent, the labels stay. */
  labels?: Record<string, StatusPageLabel>
  /** In base64. Absent, the logo stays, and empty removes it. */
  logo?: string
  /** Absent, the password stays, and empty removes it. Only for a Tako Pro that knows it. */
  password?: string
}

export interface StatusPages {
  pages: StatusPage[]
  /** Missing from a Tako Pro that would drop labels and folded groups. */
  hasLabels?: boolean
  /** Why the last email did not go. */
  mailError: string
}

export const getStatusPages = () => apiGet<StatusPages>(`${PATH}/api/pages`)

export const saveStatusPage = (page: StatusPageDraft) =>
  apiPut<StatusPages>(`${PATH}/api/page`, page)

export const deleteStatusPage = (id: string) =>
  apiPost<StatusPages>(`${PATH}/api/page-delete`, { id })

export const postAnnouncement = (it: AnnouncementDraft) =>
  apiPost<StatusPages>(`${PATH}/api/announcement`, it)

export const updateAnnouncement = (it: AnnouncementUpdate) =>
  apiPost<StatusPages>(`${PATH}/api/announcement-update`, it)

export const deleteAnnouncement = (id: string) =>
  apiPost<StatusPages>(`${PATH}/api/announcement-delete`, { id })

export const statusPageLogoUrl = (id: string) =>
  `${API_BASE}${PATH}/api/logo?${new URLSearchParams({ id })}`

/** The logo of the main brand. Its ID keeps the browser from showing an old one. */
export const mainLogoUrl = (id: string) =>
  `${API_BASE}${PATH}/api/logo?${new URLSearchParams({ v: id })}`

export const getFuguReview = () =>
  apiGet<{ findings: FuguFinding[] }>(`${PATH}/api/review`)

export const dismissFuguFinding = (finding: FuguFinding) =>
  apiPost(`${PATH}/api/dismissals`, {
    serviceId: finding.serviceId,
    rules: finding.rules,
    path: finding.path,
  })

/** Who gets which report by email. */
export interface ReportMailing {
  /** Empty for all of them. */
  project: string
  every: "week" | "month"
  to: string[]
}

export interface ReportMailings {
  /** With why the last one did not go, empty when it did. */
  mailings: (ReportMailing & { error: string })[]
  hasMailServer: boolean
}

export const getReportMailings = () =>
  apiGet<ReportMailings>(`${PATH}/api/mailings`)

/** Replaces all of them. */
export const saveReportMailings = (mailings: ReportMailing[]) =>
  apiPut<ReportMailings>(`${PATH}/api/mailings`, { mailings })

export const getFuguReports = () => apiGet<FuguReports>(`${PATH}/api/reports`)

const reportQuery = (period: string, project: string) =>
  new URLSearchParams({ period, ...(project && { project }) }).toString()

export const getFuguReport = (period: string, project: string) =>
  apiGet<FuguReport>(`${PATH}/api/report?${reportQuery(period, project)}`)

const yearQuery = (project: string) =>
  project ? `?${new URLSearchParams({ project })}` : ""

export const getFuguYear = (project: string) =>
  apiGet<FuguYear>(`${PATH}/api/year${yearQuery(project)}`)

export const fuguYearUrl = (project: string) =>
  `${API_BASE}${PATH}/api/year.csv${yearQuery(project)}`

export const fuguReportUrl = (period: string, project: string) =>
  `${API_BASE}${PATH}/api/report.pdf?${reportQuery(period, project)}`

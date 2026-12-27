import { API_BASE, apiDelete, apiGet, apiPost, apiPut } from "@/lib/api"

export type FuguProPhase =
  | "none"
  | "active"
  | "grace"
  | "ended"
  | "revoked"
  | "invalid"

export interface FuguProSettings {
  /** Stands above each report, such as the name of an agency. */
  reportName: string
  weeklyOff: boolean
  /** Stops the weekly look for revoked licences. */
  listOff: boolean
}

export interface FuguProStatus extends FuguProSettings {
  phase: FuguProPhase
  pro: boolean
  licenseId?: string
  plan?: string
  maxNodes?: number
  nodesInUse: number
  /** The last day of the licence. */
  expiresAt?: string
  /** The first moment without Pro. */
  until?: string
  /** Why the stored licence does not count. */
  error?: string
  listIssuedAt?: string
  listCheckedAt?: string
  listError?: string
}

export interface FuguPro {
  /** Whether there is an image to install. */
  available: boolean
  installed: boolean
  applying: boolean
  error: string
  installationId: string
  /** Its own report, missing until the first one. */
  status?: FuguProStatus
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
  rules: { name: string; n: number }[]
}

export interface FuguReports {
  weeks: FuguPeriod[]
  months: FuguPeriod[]
  projects: string[]
}

const PATH = "/fugu/pro"

export const getFuguPro = () => apiGet<FuguPro>(PATH)
export const installFuguPro = () => apiPost<FuguPro>(PATH)

/** `purge` also deletes the licence and the statistics. */
export const removeFuguPro = (purge: boolean) =>
  apiDelete<FuguPro>(`${PATH}?purge=${purge}`)

const saveLicence = (text: string) =>
  apiPut<FuguProStatus>(`${PATH}/api/licence`, { text })

/**
 * Only the program can check a licence, so this installs it first. When the licence is refused, a
 * program that was not there before is removed again. What it stored earlier stays.
 */
export async function activateFuguPro(text: string) {
  let pro = await getFuguPro()
  if (pro.installed && pro.status) return saveLicence(text)

  const isNew = !pro.installed
  if (isNew) pro = await installFuguPro()
  try {
    while (!pro.status) {
      if (!pro.applying && pro.error) throw new Error(pro.error)
      await new Promise((resolve) => setTimeout(resolve, 1_000))
      pro = await getFuguPro()
      if (!pro.installed) throw new Error("Tako Pro was uninstalled meanwhile.")
    }
    return await saveLicence(text)
  } catch (error) {
    // Why it failed matters more than a failed removal. The page shows what is still installed.
    if (isNew) await removeFuguPro(false).catch(() => {})
    throw error
  }
}

export const saveFuguProSettings = (settings: FuguProSettings) =>
  apiPut<FuguProStatus>(`${PATH}/api/settings`, settings)

/** Without a list, the server loads the newest one. */
export const updateFuguLicenceList = (list = "") =>
  apiPost<FuguProStatus>(`${PATH}/api/list`, { list })

export const getFuguReview = () =>
  apiGet<{ findings: FuguFinding[] }>(`${PATH}/api/review`)

export const dismissFuguFinding = (finding: FuguFinding) =>
  apiPost(`${PATH}/api/dismissals`, {
    serviceId: finding.serviceId,
    rules: finding.rules,
    path: finding.path,
  })

export const getFuguReports = () => apiGet<FuguReports>(`${PATH}/api/reports`)

const reportQuery = (period: string, project: string) =>
  new URLSearchParams({ period, ...(project && { project }) }).toString()

export const getFuguReport = (period: string, project: string) =>
  apiGet<FuguReport>(`${PATH}/api/report?${reportQuery(period, project)}`)

export const fuguReportUrl = (period: string, project: string) =>
  `${API_BASE}${PATH}/api/report.pdf?${reportQuery(period, project)}`

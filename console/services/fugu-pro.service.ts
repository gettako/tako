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

export const saveFuguLicence = (text: string) =>
  apiPut<FuguProStatus>(`${PATH}/api/licence`, { text })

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

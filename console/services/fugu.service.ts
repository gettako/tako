import { apiDelete, apiGet, apiPost, apiPut } from "@/lib/api"
import { persistSetting } from "@/services/settings.service"

/** Fugu itself is "down", or it runs and cannot reach CrowdSec: "engine_down". */
export type FuguHealth = "running" | "degraded" | "engine_down" | "down"

/** Fugu on a node. */
export interface FuguNode {
  installed: boolean
  /** A change is on its way to the node. */
  applying: boolean
  /** Another change waits for the end of that one. */
  queued: boolean
  /** Fugu is on its way out. Until then it checks requests and holds bans. */
  removing: boolean
  error: string
  /** Missing without Fugu. */
  health?: FuguHealth
  healthSince?: string
  /** What the containers use now. One without a recent sample is missing. */
  usage: { fugu?: FuguUsage; crowdsec?: FuguUsage }
  /** The daily look for new detection rules. */
  rules: { checkedAt?: string; error?: string }
  update?: AddonUpdate
}

/** Whether there is a newer build. Missing when the version belongs to the installed Tako. */
export interface AddonUpdate {
  /** The commit it was built from. */
  build?: string
  available: boolean
  checking: boolean
  updating: boolean
  /** Why the last check or update failed. */
  error?: string
  checkedAt?: string
}

export interface FuguUsage {
  /** 100 is one core. */
  cpuPercent: number
  memoryUsedMb: number
}

/** The most both used in five minutes. */
export interface FuguUsagePoint {
  at: string
  fugu: FuguUsage
  crowdsec: FuguUsage
}

export type FuguMode = "off" | "monitor" | "block"
export type FuguProfile = "standard" | "strict"

/** Switches a rule off for a path, or for all below it when the path ends in /*. */
export interface FuguExclusion {
  path: string
  rule: string
  /** Only in this field, such as ARGS.content. */
  field?: string
}

export interface FuguSettings {
  mode: FuguMode
  profile: FuguProfile
  /** Takes the service offline while Fugu or CrowdSec is down. */
  failClosed: boolean
  /** Such as 30m or 4h. Empty: never. */
  ban: string
  exclusions: FuguExclusion[]
}

export interface ServiceFugu extends FuguSettings {
  node: FuguNode
  /** The addresses that the service refuses now. */
  bans: FuguBanned[]
  /** The checks of the last hour, if there were any. */
  checks?: { count: number; p50Ms: number; p95Ms: number }
}

export interface FuguBanned {
  id: string
  /** One address, or a whole /64 network for IPv6. */
  address: string
  since: string
  until: string
  /** An operator banned it, and not Fugu itself. */
  manual: boolean
  /** The services whose bans made all others refuse it too. Missing when it is not shared. */
  sharedFrom?: FuguBanSource[]
}

/** A service that banned an address by itself. */
export interface FuguBanSource {
  id: string
  name: string
  projectId: string
}

/** Part of Tako Pro. */
export interface FuguSharing {
  enabled: boolean
  /** Addresses and networks whose bans are never shared. */
  except: string[]
  /** Missing when it is private. */
  yourAddress?: string
  /** Without a license there are none. */
  bans: {
    id: string
    address: string
    since: string
    until: string
    from: FuguBanSource[]
  }[]
}

export interface FuguRule {
  name: string
  variables: string[]
}

/** A rule to skip, in all of a path or in one field on it. */
export type SkippedRule = Pick<FuguExclusion, "rule" | "field">

export interface FuguEvent {
  seq: number
  id: string
  serviceId: string
  serviceName: string
  projectId: string
  at: string
  action: string
  clientIp: string
  /** Where the address is, if the server knows: a country code and the network. */
  country?: string
  asn?: number
  asOwner?: string
  method: string
  host: string
  path: string
  /** Of a request that matched a rule, without credentials. */
  query?: string
  userAgent?: string
  /** The names of the fields that matched, never their content. */
  rules: FuguRule[]
  /** How long the check took. */
  engineMs?: number
  /** The same for all repeats of an attack. */
  groupId?: string
  /** In a grouped list, the number of repeats and the time of the first. */
  count?: number
  since?: string
}

/** The events of an hour, by whether they reached the service. */
export interface FuguHour {
  at: string
  stopped: number
  /** The stopped ones that began a ban. */
  banned: number
  passed: number
}

/** The events from the addresses of a country. */
export interface FuguCountry {
  /** ISO 3166-1 code. */
  country: string
  events: number
  addresses: number
}

export type FuguResult = "blocked" | "banned" | "passed"

export interface FuguEventFilters {
  /** The ID of a service. */
  service?: string
  result?: FuguResult
  /** Part of an address, a host with its path and query, a user agent or a rule. */
  search?: string
  /** The code of the country of the address. */
  country?: string
  /** Only the newest event of each group. */
  grouped?: boolean
  /** Only the events of this group. */
  group?: string
  /** Only this event. */
  id?: string
}

/** How many events the server returns at once. */
export const FUGU_EVENTS_PAGE = 50

const nodePath = (id: string) => `/nodes/${encodeURIComponent(id)}/fugu`
const servicePath = (id: string) => `/services/${encodeURIComponent(id)}/fugu`

export const getNodeFugu = (id: string) => apiGet<FuguNode>(nodePath(id))

/** Of the last day, oldest first. */
export const getNodeFuguUsage = (id: string) =>
  apiGet<FuguUsagePoint[]>(`${nodePath(id)}/usage`)

export const installNodeFugu = (id: string) => apiPost<FuguNode>(nodePath(id))

/** Downloads the newest build and leaves settings and data alone. */
export const updateNodeFugu = (id: string) =>
  apiPost<FuguNode>(`${nodePath(id)}/update`)

/** Removes CrowdSec too. `purge` also deletes the settings, the events and the data on the node. */
export const removeNodeFugu = (id: string, purge: boolean) =>
  apiDelete<FuguNode>(`${nodePath(id)}?purge=${purge}`)

export interface FuguOverview {
  /** Whether a node has Fugu, or events of one are left. */
  inUse: boolean
  /** How long events are kept. */
  eventDays: number
  /** Whether there is a key to ask CrowdSec about an address. */
  ctiKey: boolean
}

export const getFugu = () => apiGet<FuguOverview>("/fugu")

/** Deletes what is older at once. */
export const setFuguEventDays = (eventDays: number) =>
  apiPut<FuguOverview>("/fugu", { eventDays })

/** What the master knows about an address without asking anyone. */
export interface FuguAddress {
  events: number
  /** Most events first. */
  services: { id: string; name: string; projectId: string; events: number }[]
  firstSeen?: string
  lastSeen?: string
  /** False for an address of a private network. */
  public: boolean
  country?: string
  asn?: number
  asOwner?: string
}

export const getFuguAddress = (address: string) =>
  apiPost<FuguAddress>("/fugu/address", { address })

export interface FuguReputation {
  /** Such as malicious, suspicious, known, safe or unknown. */
  reputation: string
  behaviors: string[]
  tags: string[]
  firstSeen?: string
  lastSeen?: string
}

/** Uses a lookup of the operator's key, unless the server still has the answer. */
export const getFuguReputation = (address: string) =>
  apiPost<FuguReputation>("/fugu/address/reputation", { address })

/** An empty key removes it. */
export const setCtiKey = (key: string) =>
  persistSetting("crowdsec_cti_api_key", key)

export interface FuguForgotten {
  events: number
  /** The nodes where CrowdSec keeps its alerts of the address. */
  failed: { node: string; error: string }[]
}

export const forgetFuguAddress = (address: string) =>
  apiPost<FuguForgotten>("/fugu/events/forget", { address })

export const getServiceFugu = (id: string) =>
  apiGet<ServiceFugu>(servicePath(id))

/** Replaces all settings. */
export const saveServiceFugu = (id: string, settings: FuguSettings) =>
  apiPut<ServiceFugu>(servicePath(id), settings)

export interface FuguSampleResult {
  name: "known_hole" | "sql_injection" | "cross_site_scripting"
  /**
   * "caught" was seen and let in on purpose, "expected" is what Standard does not look for, and
   * "untested" never got to the check.
   */
  result: "blocked" | "caught" | "expected" | "missed" | "untested"
  reason?: string
}

/** What Fugu did with sample attacks on a service. */
export interface FuguTest {
  domain: string
  mode: FuguMode
  profile: FuguProfile
  /** Why visitors may not get to the node. */
  domainProblem?: string
  samples: FuguSampleResult[]
}

export const testServiceFugu = (id: string) =>
  apiPost<FuguTest>(`${servicePath(id)}/test`)

/** What the next stricter setting of a service would have refused. */
export interface FuguImpact {
  of: "block" | "strict"
  /** Missing before the first trial of Strict. */
  since?: string
  /** The end of a trial that goes on. */
  until?: string
  requests: number
  addresses: number
  /** With those that `paths` leaves out. */
  pathCount: number
  /** The most addresses first. */
  paths: FuguImpactPath[]
}

export interface FuguImpactPath {
  path: string
  reason: "rules" | "too_large" | "timeout"
  /** All that matched on this path and are not skipped. */
  rules: FuguRule[]
  requests: number
  addresses: number
  /** The newest request. */
  at: string
  method: string
  query?: string
}

export const getFuguImpact = (id: string) =>
  apiGet<FuguImpact>(`${servicePath(id)}/impact`)

/** Starting one forgets what the last one found. */
export const setFuguStrictTrial = (id: string, on: boolean) =>
  on
    ? apiPost<FuguImpact>(`${servicePath(id)}/strict-trial`)
    : apiDelete<FuguImpact>(`${servicePath(id)}/strict-trial`)

export type FuguField = "ip" | "path" | "host" | "user_agent" | "method"

export interface FuguCondition {
  field: FuguField
  is: "equal" | "contains" | "below" | "in" | "country" | "asn"
  not?: boolean
  /** Countries and networks are separated by commas. */
  value: string
}

/** A rule of the operator. The first one that matches a request decides. */
export interface FuguOwnRule {
  id: string
  name: string
  /** A watched request is let in too, but its attacks are logged. */
  action: "allow" | "watch" | "deny"
  enabled: boolean
  /** Missing for all services. */
  serviceId?: string
  /** All conditions of one group have to hold. */
  any: FuguCondition[][]
  since: string
  /** Missing without an end. */
  until?: string
  /** Why a deny rule refuses nothing now. */
  idle?: string
  /** How many requests it decided. */
  matches: number
  lastMatch?: string
}

export interface FuguServiceMode {
  serviceId: string
  mode: FuguMode
  /** Whether the node of the service has Fugu. */
  installed: boolean
  /** In the last 24 hours, blocked or not. */
  attacks: number
  /** Missing when none is kept. */
  lastAttack?: string
}

/** Without databases. */
export const getFuguServices = () => apiGet<FuguServiceMode[]>("/fugu/services")

export type FuguRuleChange = Omit<
  FuguOwnRule,
  "id" | "since" | "until" | "idle" | "matches" | "lastMatch"
> & {
  /** Missing for a new rule. */
  id?: string
  /** 0 for good. Without it, the end stays. */
  minutes?: number
  /** From 0. Without it, a new rule comes last and another one stays where it is. */
  position?: number
}

export const getFuguRules = () => apiGet<FuguOwnRule[]>("/fugu/rules")

/** Adds a rule without an id, and replaces the one that has it. */
export const saveFuguRule = ({ id, ...rule }: FuguRuleChange) =>
  id
    ? apiPut<FuguOwnRule[]>(`/fugu/rules/${encodeURIComponent(id)}`, rule)
    : apiPost<FuguOwnRule[]>("/fugu/rules", rule)

/** Saves nothing when the rules are no longer in the order `from`. */
export const orderFuguRules = (order: { from: string[]; to: string[] }) =>
  apiPut<FuguOwnRule[]>("/fugu/rules/order", order)

export const deleteFuguRule = (id: string) =>
  apiDelete<FuguOwnRule[]>(`/fugu/rules/${encodeURIComponent(id)}`)

export const liftFuguBan = (serviceId: string, banId: string) =>
  apiDelete<ServiceFugu>(
    `${servicePath(serviceId)}/bans/${encodeURIComponent(banId)}`
  )

const SHARED_BANS = "/fugu/shared-bans"

export const getFuguSharing = () => apiGet<FuguSharing>(SHARED_BANS)

export const saveFuguSharing = (
  choice: Pick<FuguSharing, "enabled" | "except">
) => apiPut<FuguSharing>(SHARED_BANS, choice)

/** Ends all bans of its address, on all services. */
export const liftSharedFuguBan = (banId: string) =>
  apiDelete<FuguSharing>(`${SHARED_BANS}/${encodeURIComponent(banId)}`)

/** Newest first. `before` is the seq of the oldest event already loaded. */
export const getFuguEvents = (filters: FuguEventFilters, before?: number) =>
  apiGet<FuguEvent[]>(`/fugu/events?${toParams({ ...filters, before })}`)

/** Oldest first. An hour without events is left out. */
export const getFuguHours = (filters: FuguEventFilters, days: number) =>
  apiGet<FuguHour[]>(`/fugu/hours?${toParams({ ...filters, days })}`)

/** The top five, most events first. */
export const getFuguCountries = (filters: FuguEventFilters, days: number) =>
  apiGet<FuguCountry[]>(`/fugu/countries?${toParams({ ...filters, days })}`)

export interface FuguSources {
  /** All that are still kept of that time. */
  requests: number
  /** The top five. */
  addresses: {
    address: string
    country?: string
    asOwner?: string
    events: number
  }[]
}

/** An empty project means all. */
export const getFuguSources = (from: string, until: string, project: string) =>
  apiGet<FuguSources>(`/fugu/sources?${toParams({ from, until, project })}`)

function toParams(values: object): URLSearchParams {
  const params = new URLSearchParams()
  for (const [name, value] of Object.entries(values)) {
    if (value) params.set(name, String(value))
  }
  return params
}

import { apiDelete, apiGet, apiPost, apiPut } from "@/lib/api"

/** Fugu on a node. */
export interface FuguNode {
  installed: boolean
  /** A change is on its way to the node. */
  applying: boolean
  error: string
}

export type FuguMode = "off" | "monitor" | "block"
export type FuguProfile = "standard" | "strict"

/** Switches a rule off for a path, or for all below it when the path ends in /*. */
export interface FuguExclusion {
  path: string
  rule: string
}

export interface FuguSettings {
  mode: FuguMode
  profile: FuguProfile
  /** Takes the service offline while Fugu is down. */
  failClosed: boolean
  /** Such as 30m or 4h. Empty: never. */
  ban: string
  allow: string[]
  exclusions: FuguExclusion[]
}

export interface ServiceFugu extends FuguSettings {
  node: FuguNode
}

export interface FuguEvent {
  seq: number
  id: string
  at: string
  action: string
  clientIp: string
  method: string
  host: string
  path: string
  /** The names of the fields that matched, never their content. */
  rules: { name: string; variables: string[] }[]
}

/** How many events the server returns at once. */
export const FUGU_EVENTS_PAGE = 50

const nodePath = (id: string) => `/nodes/${encodeURIComponent(id)}/fugu`
const servicePath = (id: string) => `/services/${encodeURIComponent(id)}/fugu`

export const getNodeFugu = (id: string) => apiGet<FuguNode>(nodePath(id))

export const installNodeFugu = (id: string) => apiPost<FuguNode>(nodePath(id))

export const removeNodeFugu = (id: string) => apiDelete<FuguNode>(nodePath(id))

export const getServiceFugu = (id: string) =>
  apiGet<ServiceFugu>(servicePath(id))

/** Replaces all settings. */
export const saveServiceFugu = (id: string, settings: FuguSettings) =>
  apiPut<ServiceFugu>(servicePath(id), settings)

/** Newest first. `before` is the seq of the oldest event already loaded. */
export const getFuguEvents = (id: string, before?: number) =>
  apiGet<FuguEvent[]>(
    `${servicePath(id)}/events${before ? `?before=${before}` : ""}`
  )

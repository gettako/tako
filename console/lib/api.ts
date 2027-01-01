import { actionMessage } from "@/lib/action-messages"
import type { FuguHealth } from "@/services/fugu.service"
import type { AuditCategory } from "@/types/platform"

export const DEFAULT_PORTS = {
  HTTP: 8080,
  GRPC: 50051,
  CONSOLE: 3000,
  TRAEFIK_WEB: 80,
  TRAEFIK_WEBSECURE: 443,
} as const

export const STORAGE_KEYS = {
  NODES_VIEW_MODE: "tako_view_mode_nodes",
  NODES_LAYOUT: "tako_nodes_layout",
  GITHUB_RETURN_NOTE: "tako_github_setup_url_note",
  SETUP_CARD: "tako_setup_card",
  REPORT_HINT: "tako_report_hint",
  PROJECTS_VIEW_MODE: "tako_view_mode_projects",
  SERVICES_VIEW_MODE: "tako_view_mode_services",
} as const

export const CUSTOM_EVENTS = {
  UNAUTHORIZED: "tako:unauthorized",
  ACTION_DONE: "tako:action-done",
} as const

import type {
  DomainCertificate,
  HealthChange,
  ImageCheck,
} from "@/types/platform"

export const API_BASE = "/api/v1" as const

export class ApiError extends Error {
  status: number
  code?: string

  constructor(message: string, status: number, code?: string) {
    super(message)
    this.name = "ApiError"
    this.status = status
    this.code = code
  }
}

export interface ApiNodeUsage {
  cpuPercent: number
  memoryUsedMb: number
  memoryLimitMb: number
  diskUsedGb?: number
  diskTotalGb?: number
  networkRxKbps?: number
  networkTxKbps?: number
}

export interface ApiNode {
  id: string
  name: string
  /** What the agent reports; `name` starts as it. */
  hostname?: string
  ipAddress: string
  publicIp?: string
  role: "leader" | "worker" | string
  status: "online" | "offline" | "degraded" | string
  cpuTotalCores: number
  memoryTotalMb: number
  diskTotalGb: number
  usage: ApiNodeUsage
  servicesCount: number
  agentConnected: boolean
  ingressStatus?: "active" | "disabled" | "degraded" | "restarting"
  draining?: boolean
  drained?: boolean
  fugu?: FuguHealth | "applying" | "unknown"
  agentVersion?: string
  agentCommit?: string
  agentChannel?: string
  /** How the agent build relates to the master: unknown when the agent does not report one. */
  agentBuild?: "current" | "behind" | "ahead" | "differs" | "unknown"
  dockerVersion: string
  os: string
  kernelVersion?: string
  uptime: string
  lastHeartbeat?: string
  /** Where the user placed the node on the map. Absent until then. */
  location?: { latitude: number; longitude: number; city?: string }
  /** Name shown for the node on the map. Needs no position. */
  label?: string
  /** ISO country the node's public IP resolves to, looked up offline. */
  locationCountry?: string
  /** "manual" once the user placed or labelled the node. */
  locationSource?: "auto" | "manual"
}

export interface ApiProject {
  id: string
  name: string
  slug: string
  description: string
  environment: string
  status: string
  tags: string[]
  createdAt: string
  updatedAt: string
  servicesCount: number
  healthyServicesCount: number
}

export interface ApiDeploymentStep {
  name: string
  status: string
  startedAt?: string
  finishedAt?: string
  durationMs?: number
  logs?: string[]
}

export interface ApiDeployment {
  id: string
  serviceId: string
  serviceName?: string
  serviceSlug?: string
  projectId?: string
  projectName?: string
  nodeId?: string
  nodeName?: string
  commitHash: string
  commitMessage: string
  branch: string
  author: string
  status: string
  url: string
  steps: ApiDeploymentStep[] | string
  logs?: string
  durationMs: number
  startedAt: string
  finishedAt?: string
  createdAt: string
}

export interface ApiDomain {
  id: string
  domain: string
  ssl: boolean
  primary: boolean
  port: number
  path: string
  internalPath?: string
  targetService?: string
  createdAt: string
  authUsers?: string[]
  certificate?: DomainCertificate
}

export interface ApiServiceEnvVar {
  id: string
  key: string
  value: string
  isSecret: boolean
}

export interface ApiServiceVolume {
  type: "volume" | "bind" | string
  source: string
  target: string
  readOnly?: boolean
}

export interface ApiServicePortMapping {
  hostPort: number
  containerPort: number
  protocol: "tcp" | "udp" | string
  hostIp?: string
}

export interface ApiServiceLimits {
  cpuCores: number
  memoryMb: number
  swapMb: number
}

export interface ApiServiceUsage {
  cpuPercent: number
  memoryUsedMb: number
  memoryLimitMb: number
  networkRxKbps: number
  networkTxKbps: number
  /** Docker state ("restarting") and health ("unhealthy"), absent from older agents. */
  containerState?: string
  containerHealth?: string
}

/** Docker inspect data of one running container; exitCode, finishedAt and oomKilled describe the last exit. */
export interface ApiContainerRuntime {
  name: string
  state?: string
  health?: string
  restartCount: number
  exitCode: number
  startedAt?: string
  finishedAt?: string
  oomKilled: boolean
}

export interface ApiServiceAutoScaling {
  enabled: boolean
  minReplicas: number
  maxReplicas: number
  targetCpuPercent: number
  metric: string
  targetMemoryPercent: number
  scaleDownCpuPercent: number
  cooldownSeconds: number
}

export interface ApiService {
  id: string
  /** Set by an update that was saved but not applied by the node. */
  warning?: string
  projectId: string
  nodeId: string
  nodeName?: string
  name: string
  slug: string
  type: string
  status: string
  repository?: string
  branch?: string
  commitHash?: string
  watchPaths?: string[]
  triggerType?: "push" | "tag" | string
  tagPattern?: string
  dockerfile?: string
  buildCommand?: string
  composeFile?: string
  composeServices?: { name: string; ports: number[] }[]
  image?: string
  upstream?: string
  databaseType?: string
  databaseVersion?: string
  connectionString?: string
  internalConnectionString?: string
  ports: number[]
  portMappings?: ApiServicePortMapping[]
  domains: string[]
  domainDetails?: ApiDomain[]
  openPorts?: string[]
  publishToHost: boolean
  autoRollbackEnabled: boolean
  replicas: number
  limits: ApiServiceLimits
  usage?: ApiServiceUsage
  /** Times the kernel killed the service for exceeding its memory limit in the last 24 hours. */
  oomKills?: number
  pinned?: boolean
  notes?: string
  lastOomAt?: string
  containers?: ApiContainerRuntime[]
  health?: HealthChange
  imageCheck?: ImageCheck
  icon?: { url: string; uploaded: boolean }
  autoScaling?: ApiServiceAutoScaling
  envVars?: ApiServiceEnvVar[]
  volumes?: ApiServiceVolume[]
  lastDeployment?: ApiDeployment
  maintenanceMode: boolean
  healthCheckPath?: string
  healthCheckPort?: number
  healthCheckInterval?: number
  healthCheckTimeout?: number
  healthCheckRetries?: number
  healthCheckInitialDelay?: number
  registryId?: string
  createdAt: string
  updatedAt: string
}

export interface ApiAuditLog {
  id: string
  actor: {
    id: string
    name: string
    email: string
    avatarUrl?: string
  }
  action: string
  targetType: string
  targetId: string
  targetName: string
  metadata?: Record<string, unknown>
  ipAddress: string
  timestamp: string
  category?: AuditCategory
  status?: "success" | "failure"
}

export interface ApiUser {
  id: string
  name: string
  email: string
  role: string
  avatarUrl?: string
  twoFactorEnabled?: boolean
  createdAt: string
}

export interface ApiCurrentUser {
  id: string
  name: string
  email: string
  role: string
  handle?: string
  avatarUrl?: string
  twoFactorEnabled: boolean
  createdAt?: string
}

export interface ApiTwoFactorSetupResponse {
  secret: string
  otpauthUrl: string
}

export interface ApiLoginResponse {
  token?: string
  requiresTwoFactor?: boolean
  user?: ApiCurrentUser
}

export interface ApiRegistry {
  id: string
  name: string
  serverUrl: string
  username: string
  password: string
  createdAt: string
  updatedAt: string
}

export interface ApiSnapshot {
  id: string
  filename: string
  sizeBytes: number
  sizeMb: number
  checksum: string
  status: string
  /** Why it was taken, for example "before moving from nightly+a1b2c3d to stable". */
  label?: string
  origin?: "manual" | "scheduled" | "pre_update"
  encrypted?: boolean
  pinned?: boolean
  locked?: string
  locations?: ("local" | "s3")[]
  s3Error?: string
  createdAt: string
}

export interface ApiAlertRule {
  id:
    | "node_disk"
    | "node_memory"
    | "node_offline"
    | "service_down"
    | "service_oom"
    | "cron_failed"
    | "fugu_down"
    | "domain_dns"
    | "backup_failed"
    | "backup_overdue"
  enabled: boolean
  /** Percent. Only on rules that have one, like minutes. */
  threshold?: number
  minutes?: number
}

export interface ApiAlertRuleStatus extends ApiAlertRule {
  /** Names of what it fires for now. */
  firing: string[]
  lastFiredAt?: string
  lastTarget?: string
}

/** Something that is wrong now. */
export interface ApiFiringAlert {
  rule: ApiAlertRule["id"] | "certificate"
  /** The node, service, domain or cron job it is about. */
  name: string
  since?: string
  nodeId?: string
  serviceId?: string
  projectId?: string
  /** The backup of a database, not of the volumes. */
  database?: boolean
}

export interface ApiAlerts {
  /** The newest first. */
  firing: ApiFiringAlert[]
  rules: ApiAlertRuleStatus[]
  deliveryFailures: {
    channel: string
    title: string
    error: string
    failedAt: string
  }[]
}

export interface ApiBackupHealth {
  state: "failed" | "never" | "stale" | "copy_failed" | "ok" | "none"
  scheduled: boolean
  lastSuccessAt?: string
  locations?: ("local" | "s3")[]
  failedAt?: string
  error?: string
}

export interface ApiBackupStatus {
  snapshot: ApiBackupHealth
  services: (ApiBackupHealth & {
    serviceId: string
    serviceName: string
    projectId: string
  })[]
}

export interface ApiVolumeBackupConfig {
  id: string
  serviceId: string
  volumeSource: string
  volumeTarget: string
  volumeType: "volume" | "bind" | string
  enabled: boolean
  cronSchedule: string
  retentionCount: number
  destinationBucketId: string
  prefix: string
  lastBackupAt: string
  lastBackupStatus: string
  createdAt: string
  updatedAt: string
}

export interface ApiVolumeBackup {
  id: string
  serviceId: string
  configId: string
  volumeSource: string
  volumeTarget: string
  volumeType: "volume" | "bind" | string
  filename: string
  s3Key: string
  destinationBucketId: string
  sizeBytes: number
  checksum: string
  status: string
  storageSource: string
  errorMessage?: string
  createdAt: string
  completedAt?: string
}

export interface ApiSession {
  id: string
  userId: string
  ipAddress: string
  userAgent: string
  device: string
  location: string
  current: boolean
  lastActive: string
}

export interface ApiPasskey {
  id: string
  name: string
  createdAt: string
  lastUsedAt?: string
}

export interface ApiMetricPoint {
  timestamp: string
  cpu: number
  memory: number
  memoryPercent?: number
  networkRx: number
  networkTx: number
  disk: number
  diskPercent?: number
}

export type ApiOtaNodeState =
  | "pending"
  | "updating"
  | "succeeded"
  | "failed"
  | "rolled_back"
  | "skipped"

export interface ApiOtaNode {
  nodeId: string
  name: string
  master: boolean
  from?: string
  state: ApiOtaNodeState
  message?: string
  /** The node updater's last log lines, set when the node failed or rolled back. */
  log?: string
}

/** An ordered cluster update: workers one at a time, the master last. */
export interface ApiOtaRun {
  id: string
  target: string
  tag?: string
  /** Set when the run moves the cluster to this channel. */
  channel?: "stable" | "nightly"
  snapshotId?: string
  state: "running" | "succeeded" | "failed"
  message?: string
  nodes: ApiOtaNode[]
}

export type ApiChannel = "stable" | "nightly"

/** Whether the cluster may move to a channel, and the build it would install. */
export interface ApiChannelOption {
  channel: ApiChannel
  current?: boolean
  allowed: boolean
  requiresConfirmation?: boolean
  /** Why the move is refused, or what it costs. */
  reason?: string
  target?: {
    label: string
    tag?: string
    commit: string
    schemaVersion: number
    protocolVersion: number
  }
}

export interface ApiChannelInfo {
  channel: ApiChannel
  schemaVersion: number
  protocolVersion: number
  options: ApiChannelOption[]
}

export interface ApiSystemDatabase {
  /** False when the database has no file on disk. */
  available: boolean
  sizeBytes: number
  /** The write-ahead log beside the main file; it counts toward the size. */
  walBytes: number
}

export interface ApiSystemVersion {
  currentVersion: string
  commit?: string
  channel?: string
  buildTime?: string
  latestVersion: string
  updateAvailable: boolean
  /** up_to_date, available, or unknown when the check could not tell. */
  updateStatus?: "up_to_date" | "available" | "unknown"
  commitsBehind?: number
  /** The first commits of main this build lacks, oldest first; commitsBehind may be larger. */
  incoming?: { sha: string; title: string }[]
  releaseUrl: string
  releaseNotes: string
  checkedAt: string
}

export interface ApiCronJob {
  id: string
  serviceId: string
  name: string
  schedule: string
  command: string
  status: string
  lastRunAt?: string
  nextRunAt?: string
  lastStatus?: string
  createdAt: string
}

export interface ApiCronRun {
  id: string
  cronJobId: string
  startedAt: string
  finishedAt?: string
  durationMs: number
  status: string
  exitCode: number
  output: string
}

export interface ApiAccessLog {
  timestamp: string
  clientIp: string
  method: string
  path: string
  protocol: string
  statusCode: number
  durationMs: number
  routerName: string
  serviceName: string
  userAgent: string
  nodeId?: string
  nodeName?: string
  host?: string
  /** Visitor country code, only when the admin turned visitor countries on. */
  country?: string
  /** Set when Fugu took the request for an attack. */
  fugu?: {
    id: string
    result: "blocked" | "passed" | "banned" | "unclear"
  }
}

export interface ApiErrorBody {
  error?: string
  message?: string
  code?: string
}

function errorMessage(status: number, body: unknown): string {
  if (body && typeof body === "object") {
    const candidate = body as ApiErrorBody
    if (candidate.error) return candidate.error
    if (candidate.message) return candidate.message
  }
  return `Request failed with status ${status}`
}

// The HTTP-only cookie is the session. Earlier versions also kept a copy where any script could read it.
if (typeof window !== "undefined") localStorage.removeItem("tako_token")

export async function apiRequest<T>(
  path: string,
  init: RequestInit = {},
  onHeaders?: (headers: Headers) => void
): Promise<T> {
  const headers = new Headers(init.headers)
  if (init.body && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json")
  }

  let response: Response
  try {
    response = await fetch(`${API_BASE}${path}`, {
      ...init,
      headers,
      credentials: "same-origin",
      cache: "no-store",
    })
  } catch {
    throw new ApiError("Tako server is unreachable", 0)
  }

  if (!response.ok) {
    if (response.status === 401 && typeof window !== "undefined") {
      window.dispatchEvent(new Event(CUSTOM_EVENTS.UNAUTHORIZED))
    }
    let body: unknown = null
    const contentType = response.headers.get("content-type") ?? ""
    try {
      body = contentType.includes("application/json")
        ? await response.json()
        : await response.text()
    } catch {
      body = null
    }
    const code =
      body && typeof body === "object" ? (body as ApiErrorBody).code : undefined
    throw new ApiError(
      errorMessage(response.status, body),
      response.status,
      code
    )
  }

  onHeaders?.(response.headers)
  const done = actionMessage(init.method ?? "GET", path)
  if (done && typeof window !== "undefined") {
    window.dispatchEvent(
      new CustomEvent(CUSTOM_EVENTS.ACTION_DONE, { detail: done })
    )
  }
  if (response.status === 204) {
    return undefined as T
  }

  const contentType = response.headers.get("content-type") ?? ""
  if (contentType.includes("application/json")) {
    return (await response.json()) as T
  }
  return (await response.text()) as T
}

export function apiGet<T>(path: string): Promise<T> {
  return apiRequest<T>(path, { method: "GET" })
}

export function apiPost<T>(path: string, body?: unknown): Promise<T> {
  return apiRequest<T>(path, {
    method: "POST",
    body: body === undefined ? undefined : JSON.stringify(body),
  })
}

export function apiPut<T>(path: string, body?: unknown): Promise<T> {
  return apiRequest<T>(path, {
    method: "PUT",
    body: body === undefined ? undefined : JSON.stringify(body),
  })
}

export function apiPatch<T>(path: string, body?: unknown): Promise<T> {
  return apiRequest<T>(path, {
    method: "PATCH",
    body: body === undefined ? undefined : JSON.stringify(body),
  })
}

export function apiDelete<T>(path: string): Promise<T> {
  return apiRequest<T>(path, { method: "DELETE" })
}

export interface SseHandlers {
  onEvent?: (event: string, data: unknown) => void
  onError?: () => void
}

const SSE_RECONNECT_MS = 3000

/**
 * Subscribes to a same-origin SSE endpoint. EventSource reconnects by itself
 * after a lost connection, but gives up after an answer other than 200, such as
 * the 502 of a proxy while the server restarts.
 */
export function subscribeSse(path: string, handlers: SseHandlers = {}) {
  if (typeof window === "undefined") {
    return () => {}
  }

  const handleMessage = (event: MessageEvent<string>) => {
    lastEventId = event.lastEventId
    let parsed: unknown = event.data
    try {
      parsed = JSON.parse(event.data)
    } catch {
      // Keep the raw text for non-JSON payloads.
    }
    handlers.onEvent?.(event.type || "message", parsed)
  }

  const events = [
    "snapshot",
    "services",
    "alerts",
    "fugu",
    "changed",
    "node.status_changed",
    "node.ingress_changed",
    "node.metrics",
    "requests",
  ]
  // The browser repeats it only when it reconnects by itself.
  let lastEventId = ""
  let source: EventSource
  let reconnect: ReturnType<typeof setTimeout> | undefined
  const connect = () => {
    const query = lastEventId
      ? `?lastEventId=${encodeURIComponent(lastEventId)}`
      : ""
    source = new EventSource(`${API_BASE}${path}${query}`, {
      withCredentials: true,
    })
    for (const name of events) {
      source.addEventListener(name, handleMessage as EventListener)
    }
    source.onmessage = handleMessage
    source.onerror = () => {
      handlers.onError?.()
      if (source.readyState === EventSource.CLOSED) {
        reconnect = setTimeout(connect, SSE_RECONNECT_MS)
      }
    }
  }
  connect()

  return () => {
    clearTimeout(reconnect)
    source.close()
  }
}

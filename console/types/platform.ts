import type { FuguHealth } from "@/services/fugu.service"

/** What deploys a service by itself. "none" leaves it to the Deploy button. */
export type DeployTrigger = "push" | "tag" | "none"

export const NODE_STATUS = {
  ONLINE: "online",
  DEGRADED: "degraded",
  OFFLINE: "offline",
} as const
export type NodeStatus = (typeof NODE_STATUS)[keyof typeof NODE_STATUS]

export const NODE_ROLE = {
  MASTER: "master",
  WORKER: "worker",
} as const
export type NodeRole = (typeof NODE_ROLE)[keyof typeof NODE_ROLE]

export interface ClusterNode {
  id: string
  name: string
  /** What the agent reports; `name` starts as it and an admin may change it. */
  hostname?: string
  role: NodeRole
  status: NodeStatus
  ipAddress: string
  publicIp?: string
  location: {
    code: string
    name: string
    flag: string
    city?: string
    country?: string
    lat?: number
    lng?: number
    /** The pin is the country of the node's public IP, not something the user set. */
    automatic?: boolean
  }
  agentVersion?: string
  agentBuild?: "current" | "behind" | "ahead" | "differs" | "unknown"
  dockerVersion: string
  os: string
  kernelVersion?: string
  agentConnected: boolean
  /** Whether the node can route public traffic. Unset for older servers (treated as active). */
  ingressStatus?: "active" | "disabled" | "degraded" | "restarting"
  /** Nothing new is deployed to the node. Drained once it is empty as well. */
  draining?: boolean
  drained?: boolean
  /** Unset without Fugu. */
  fugu?: FuguHealth | "applying" | "unknown"
  cpuPercent: number
  memoryPercent: number
  diskPercent: number
  totalCores: number
  totalMemoryGb: number
  diskTotalGb: number
  runningContainers: number
  servicesCount: number
  networkRxKbps?: number
  networkTxKbps?: number
  uptime: string
  lastHeartbeat: string
  lastHeartbeatAt?: string
}

export const PROJECT_ENVIRONMENT = {
  PRODUCTION: "production",
  STAGING: "staging",
  PREVIEW: "preview",
} as const
export type ProjectEnvironment =
  (typeof PROJECT_ENVIRONMENT)[keyof typeof PROJECT_ENVIRONMENT]

export interface Project {
  id: string
  name: string
  slug: string
  description: string
  environment: ProjectEnvironment
  servicesCount: number
  healthyServicesCount: number
  targetNodeIds?: string[]
  updatedAt: string
  createdAt: string
}

export const SERVICE_TYPE = {
  DOCKERFILE: "dockerfile",
  COMPOSE: "docker-compose",
  IMAGE: "image",
  /** Runs outside Tako, which only sends its domains there. */
  EXTERNAL: "external",
} as const
export type ServiceType = (typeof SERVICE_TYPE)[keyof typeof SERVICE_TYPE]

export const SERVICE_TYPE_LABELS: Record<ServiceType, string> = {
  [SERVICE_TYPE.DOCKERFILE]: "Dockerfile",
  [SERVICE_TYPE.COMPOSE]: "Compose",
  [SERVICE_TYPE.IMAGE]: "Image",
  [SERVICE_TYPE.EXTERNAL]: "External",
}

export const SERVICE_STATUS = {
  RUNNING: "running",
  DEPLOYING: "deploying",
  STOPPED: "stopped",
  MAINTENANCE: "maintenance",
  FAILED: "failed",
  NOT_DEPLOYED: "not deployed",
} as const
export type ServiceStatus = (typeof SERVICE_STATUS)[keyof typeof SERVICE_STATUS]

export interface PortMapping {
  host: number
  container: number
  protocol: "tcp" | "udp"
  hostIp?: string
}

export interface ServiceContainerPort {
  port: number
  protocol: "tcp" | "udp"
  name?: string
}

export interface ServiceContainer {
  name: string
  isMain?: boolean
  ports: ServiceContainerPort[]
}

export interface EnvVariable {
  key: string
  value: string
  isSecret?: boolean
}

export interface ServiceVolume {
  type: "volume" | "bind"
  source: string
  target: string
  readOnly: boolean
}

export interface VolumeBackupConfig {
  id: string
  serviceId: string
  volumeSource: string
  volumeTarget: string
  volumeType: "volume" | "bind"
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

export interface VolumeBackup {
  id: string
  serviceId: string
  configId: string
  volumeSource: string
  volumeTarget: string
  volumeType: "volume" | "bind"
  filename: string
  s3Key: string
  destinationBucketId: string
  sizeBytes: number
  checksum: string
  status: "completed" | "running" | "failed" | "restoring" | string
  storageSource: "s3" | "local" | string
  errorMessage?: string
  createdAt: string
  completedAt?: string
}

export type DeploymentStepName =
  | "Queued"
  | "Clone"
  | "Build"
  | "Push/Load image"
  | "Deploy"
  | "Health check"
  | "Live"

export const DEPLOYMENT_STEP_STATUS = {
  PENDING: "pending",
  RUNNING: "running",
  SUCCESS: "success",
  FAILED: "failed",
  SKIPPED: "skipped",
} as const
export type DeploymentStepStatus =
  (typeof DEPLOYMENT_STEP_STATUS)[keyof typeof DEPLOYMENT_STEP_STATUS]

export interface DeploymentPipelineStep {
  name: DeploymentStepName
  status: DeploymentStepStatus
  startedAt?: string
  finishedAt?: string
  durationMs?: number
  duration?: string
  description?: string
}

export const DEPLOYMENT_STATUS = {
  SUCCESS: "success",
  SUPERSEDED: "superseded",
  FAILED: "failed",
  BUILDING: "building",
  ROLLED_BACK: "rolled_back",
  CANCELLED: "cancelled",
  SKIPPED: "skipped",
  PENDING: "pending",
} as const
export type DeploymentStatus =
  (typeof DEPLOYMENT_STATUS)[keyof typeof DEPLOYMENT_STATUS]

export interface DeploymentRecord {
  id: string
  serviceId: string
  serviceName?: string
  serviceSlug?: string
  projectId?: string
  projectName?: string
  nodeId?: string
  nodeName?: string
  status: DeploymentStatus
  rawStatus?: string
  triggerBy: string
  commitHash: string
  duration: string
  startedAt: string
  startedAtIso?: string
  message: string
  branch?: string
  author?: string
  isRollback?: boolean
  previewUrl?: string
  steps?: DeploymentPipelineStep[]
  rawLogs?: string
}

export interface ServiceDomain {
  id: string
  domain: string
  path?: string
  internalPath?: string
  entryPoint?: string
  https?: boolean
  sslStatus: "active" | "issuing" | "pending"
  targetContainer?: string
  /** Compose service the domain routes to. Unset for non-Compose services. */
  targetService?: string
  targetPort: number
  targetProtocol?: "tcp" | "udp"
  isPrimary?: boolean
  createdAt?: string
  /** Usernames HTTP basic auth lets in. Empty or unset means the domain is open. */
  authUsers?: string[]
  /** What Traefik served at the last check. Unset before the first one. */
  certificate?: DomainCertificate
}

export interface DomainCertificate {
  status:
    | "valid"
    | "expiring"
    | "renewal_late"
    | "expired"
    | "default"
    | "mismatch"
    | "unchecked"
  issuer?: string
  expiresAt?: string
  daysLeft: number
  error?: string
  checkedAt: string
  /** Why there is no new one, in plain words, and what Traefik logged. */
  reason?: string
  details?: string
}

export interface ServiceResourceSpecs {
  cpuReservation: number
  cpuLimit: number
  memoryReservationMb: number
  memoryLimitMb: number
  replicas: number
  oomPolicy?: "kill" | "throttle"
  swapMb?: number
}

export interface ServiceHealthCheck {
  enabled: boolean
  path: string
  port: number
  intervalSec: number
  timeoutSec: number
  retries: number
}

export interface ServiceMetrics {
  cpuPercent: number
  memoryMb: number
  /** What Docker enforces, summed over the containers. The memory of the node when one has no limit. */
  memoryLimitMb: number
  networkRxMb: number
  networkTxMb: number
}

/** Docker inspect data of one running container; exitCode, finishedAt and oomKilled describe the last exit. */
export type HealthState =
  | "running"
  | "restarting"
  | "unhealthy"
  | "down"
  | "stopped"
  | "deploying"
  | "maintenance"
  | "unknown"

/** A state a service went into, and when. */
export interface HealthChange {
  state: HealthState
  detail?: string
  at: string
}

export interface ContainerRuntime {
  name: string
  state?: string
  health?: string
  restartCount: number
  exitCode: number
  startedAt?: string
  finishedAt?: string
  oomKilled: boolean
}

/** The last "check for update" of an image service. `error` says why it could not be made. */
export interface ImageCheck {
  image: string
  runningDigest?: string
  latestDigest?: string
  updateAvailable: boolean
  error?: string
  checkedAt: string
}

export interface ProjectService {
  id: string
  /** OOM kills in the last 24 hours and when the latest happened. */
  oomKills?: number
  lastOomAt?: string
  /** Pinned services sort first; notes is the operator's own free-text note. */
  pinned?: boolean
  notes?: string
  /** Restart count and last exit of each running container, per container for Compose. */
  containerRuntime?: ContainerRuntime[]
  /** The last recorded change of health. */
  health?: HealthChange
  imageCheck?: ImageCheck
  /** Absent when the service has neither a logo nor a favicon. */
  icon?: { url: string; uploaded: boolean }
  /** Docker state and health of the running container, when the agent reports them. */
  containerState?: string
  containerHealth?: string
  projectId: string
  name: string
  slug: string
  description: string
  type: ServiceType
  status: ServiceStatus
  targetNodeId: string
  targetNodeName?: string
  portMappings: PortMapping[]
  /** The port the app listens on; the agent uses 80 when it is not set. */
  containerPort?: number
  publishToHost: boolean
  /** Ports of the node that reach the service without Traefik. */
  openPorts?: string[]
  containers?: ServiceContainer[]
  envVars: EnvVariable[]
  volumes?: ServiceVolume[]
  dockerfileContent: string
  composeContent: string
  image?: string
  /** The address of an external service. */
  upstream?: string
  databaseType?: string
  databaseVersion?: string
  connectionString?: string
  internalConnectionString?: string
  gitRepo: string
  gitBranch: string
  commitHash?: string
  watchPaths?: string[]
  triggerType?: DeployTrigger
  tagPattern?: string
  lastDeployment: DeploymentRecord
  metrics: ServiceMetrics
  restartPolicy?: "unless-stopped"
  domains?: ServiceDomain[]
  resourceSpecs: ServiceResourceSpecs
  healthCheck?: ServiceHealthCheck
  deploymentHistory?: DeploymentRecord[]
  maintenanceMode?: boolean
  autoRollbackEnabled?: boolean
  /** What the server saved without putting it into effect, with the reason. */
  warning?: string
  autoScaling?: {
    enabled: boolean
    minReplicas: number
    maxReplicas: number
    targetCpuPercent: number
    metric: string
    targetMemoryPercent: number
    scaleDownCpuPercent: number
    cooldownSeconds: number
  }
  registryId?: string
  createdAt?: string
  updatedAt?: string
}

export interface DeploymentLogEntry {
  id: string
  timestamp: string
  level: "info" | "warn" | "error" | "success"
  step: string
  message: string
}

export interface PlatformSettings {
  masterGrpcHost: string
  masterGrpcPort: number
  clusterToken: string
  telemetryIntervalSec: number
  dockerHubUsername: string
  notificationsEnabled: boolean
  webhookUrl: string
  // Extended configuration
  organizationName?: string
  clusterRegion?: string
  timezone?: string
  maintenanceWindow?: string
  slackWebhookUrl?: string
  githubConnected?: boolean
  githubRepo?: string
  githubAppId?: string
  githubAutoDeploy?: boolean
  githubWebhookSecret?: string
  s3Enabled?: boolean
  s3Buckets?: S3BucketConfig[]
  s3Endpoint?: string
  s3Bucket?: string
  s3Region?: string
  s3AccessKey?: string
  s3SecretKey?: string
  s3ForcePathStyle?: boolean
  s3RetentionDays?: number
  backupIntervalHours?: number
  backupRetentionCount?: number
  ipAllowlist?: string
  sessionTimeoutMinutes?: number
  // Telegram
  telegramEnabled?: boolean
  telegramBotToken?: string
  telegramChatId?: string
  alertWebhookUrl?: string
  alertWebhookSecret?: string
  /** Separated by commas. */
  emailRecipients?: string
  heartbeatUrl?: string
  // Domain & Ingress
  clusterDomain?: string
  dnsProvider?: "http01" | "cloudflare"
  cloudflareApiToken?: string
  customDnsIp?: string
  // Show the small Tako credit on the page a domain serves while nothing is deployed (default on)
  placeholderBranding?: boolean
  // Backup schedule
  backupSchedule?: BackupScheduleConfig
}

export type S3BucketPurpose =
  | "artifacts"
  | "telemetry"
  | "cache"
  | "backups"
  | "general"

export interface S3BucketConfig {
  id: string
  name: string
  endpoint: string
  bucket: string
  region: string
  accessKey: string
  secretKey: string
  forcePathStyle: boolean
  isDefault: boolean
  retentionDays?: number
  purpose?: S3BucketPurpose
}

export const USER_ROLE = {
  OWNER: "owner",
  ADMIN: "admin",
  MEMBER: "member",
} as const
export type UserRole = (typeof USER_ROLE)[keyof typeof USER_ROLE]

export interface PlatformUser {
  id: string
  name: string
  email: string
  role: UserRole
  avatarUrl?: string
  twoFactorEnabled: boolean
  createdAt: string
}

export interface CurrentUserProfile {
  id: string
  name: string
  handle: string
  email: string
  role: UserRole
  avatarUrl?: string
  twoFactorEnabled: boolean
  twoFactorMethod?: "totp" | "sms"
  createdAt: string
  lastLoginAt: string
}

export interface UserSession {
  id: string
  device: string
  browser: string
  ipAddress: string
  location: string
  lastActive: string
  isCurrent: boolean
}

export interface UserPasskey {
  id: string
  name: string
  createdAt: string
  lastUsedAt: string
}

export interface PersonalAccessToken {
  id: string
  name: string
  prefix: string
  scopes: string[]
  createdAt: string
  expiresAt: string | null
  lastUsedAt: string
}

export interface PlatformUserInvite {
  id: string
  email: string
  role: UserRole
  token: string
  expiresAt: string
  createdAt: string
}

export interface DockerRegistryConfig {
  id: string
  name: string
  serverUrl: string
  username: string
  password?: string
  createdAt: string
}

export interface GitProviderConfig {
  id: string
  type: "github"
  name: string
  username: string
  connected: boolean
  connectionType: "app"
  avatarUrl?: string
  connectedAt: string
  installUrl?: string
  appSlug?: string
  appId?: number
  installationId?: number
  accountType?: string
  /** Where the owner changes the app on GitHub. */
  appSettingsUrl?: string
  /** GitHub returns to Tako after every change of an installation. False when not known. */
  setupOnUpdate?: boolean
}

export interface SyncedGitRepo {
  id: string
  providerId: string
  name: string
  fullName: string
  defaultBranch: string
  isPrivate: boolean
  htmlUrl: string
  updatedAt: string
  autoDeploy: boolean
  installationId?: number
  account?: string
  accountType?: string
}

export interface BackupScheduleConfig {
  enabled: boolean
  frequency: "hourly" | "daily" | "weekly"
  timeUtc: string
  retentionDays: number
  destinationBucketId: string
  lastBackupAt?: string
  lastBackupStatus?: "success" | "failed"
}

export interface ClusterSnapshot {
  id: string
  filename: string
  sizeMb: number
  sizeBytes: number
  checksum: string
  status: "completed" | "failed" | "in_progress"
  label?: string
  origin?: "manual" | "scheduled" | "pre_update"
  encrypted?: boolean
  pinned: boolean
  /** Why it cannot be deleted. */
  locked?: string
  locations: ("local" | "s3")[]
  s3Error?: string
  createdAt: string
  /** createdAt as an ISO timestamp. */
  takenAt: string
}

export interface ServiceBackupConfig {
  id: string
  name: string
  enabled: boolean
  cronSchedule: string
  targetContainer: string
  databaseType:
    | "postgres"
    | "mysql"
    | "mariadb"
    | "redis"
    | "mongodb"
    | "none"
    | "auto"
  databaseName?: string
  databaseUser?: string
  retentionDays: number
  destinationBucketId: string
  prefix: string
  lastBackupAt?: string
  lastBackupStatus?: string
}

/** One backup of a database. */
export interface ServiceBackupRun {
  id: string
  startedAt: string
  status: "running" | "completed" | "failed"
  error?: string
  sizeBytes: number
  bucketId?: string
}

export interface ServiceRestore {
  id: string
  backupId: string
  serviceId: string
  serviceName: string
  /** Empty for all databases. */
  database: string
  status: "running" | "completed" | "failed"
  step: string
  error?: string
  startedAt: string
  completedAt?: string
}

export interface ServiceBackupHistory {
  backups: ServiceBackupRun[]
  restores: ServiceRestore[]
}

export interface ServiceRestoreTarget {
  service: string
  database: string
  newService: boolean
}

/** The same service only with what the target answer named, so nothing else is overwritten. */
export type RestoreInto =
  | { into: "new" }
  | { into: "same"; service: string; database: string }

export interface ClusterDomainConfig {
  domain: string
  sslActive: boolean
  sslAutoRenew: boolean
  dnsProvider: "http01" | "cloudflare"
  cloudflareApiToken?: string
  customDnsIp?: string
  sslStatus: "active" | "pending_dns" | "pending_acme" | "error"
  sslIssuer?: string
  sslExpiresAt?: string
  /** Why browsers reject the certificate. */
  sslProblem?: string
  dnsVerified: boolean
  lastCheckedAt?: string
}

export interface NodeContainer {
  id: string
  name: string
  serviceName: string
  image: string
  status: "running" | "restarting" | "stopped"
  created: string
  ports: string
  cpuPercent: number
  memoryMb: number
}

export type AuditCategory =
  | "deployment"
  | "node"
  | "project"
  | "security"
  | "config"

export interface AuditLogEntry {
  id: string
  timestamp: string
  action: string
  category: AuditCategory
  actor: {
    id?: string
    name: string
    email?: string
    type: "user" | "system" | "agent"
  }
  target: string
  details: string
  status: "success" | "failure"
}

export interface HttpTrafficEvent {
  id: string
  timestamp: string
  clientIp: string
  peerIp?: string
  method: string
  path: string
  statusCode: number
  durationMs: number
  routerName?: string
  serviceName?: string
  nodeId: string
  nodeName?: string
  host?: string
  /** ISO country code of the visitor, when visitor countries are on. */
  country?: string
  /** Set when Fugu took the request for an attack. */
  fugu?: {
    id: string
    result: "blocked" | "passed" | "banned" | "unclear"
  }
  sourcePoint?: { x: number; y: number }
}

import { stripTerminalCodes } from "@/lib/terminal-codes"
import type {
  ApiAuditLog,
  ApiDeployment,
  ApiDomain,
  ApiNode,
  ApiProject,
  ApiService,
  ApiSnapshot,
  ApiUser,
  ApiRegistry,
} from "@/lib/api"
import { countryCentroid } from "@/lib/country-centroids"
import { isPrivateIp } from "@/lib/ip"
import { fromApiPortMappings } from "@/lib/ports"
import { normalizeDeploymentStatus } from "@/lib/status"
import { normalizeServiceVolumes } from "@/lib/volumes"
import {
  DEPLOYMENT_STATUS,
  DEPLOYMENT_STEP_STATUS,
  NODE_ROLE,
  NODE_STATUS,
  PROJECT_ENVIRONMENT,
  SERVICE_STATUS,
  SERVICE_TYPE,
  USER_ROLE,
  type AuditCategory,
  type AuditLogEntry,
  type ClusterNode,
  type ClusterSnapshot,
  type DeploymentLogEntry,
  type DeploymentPipelineStep,
  type DeploymentRecord,
  type DockerRegistryConfig,
  type NodeStatus,
  type PlatformUser,
  type Project,
  type ProjectEnvironment,
  type ProjectService,
  type ServiceDomain,
  type ServiceStatus,
  type ServiceType,
  DeployTrigger,
} from "@/types/platform"

/** Stands for a node without a country. `Flag` draws a globe for it. */
export const UNKNOWN_FLAG = "/images/flags/UN.png"

export function formatRelativeTime(value?: string | null): string {
  if (!value) return "Never"
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return "Unknown"

  const diffSeconds = Math.round((date.getTime() - Date.now()) / 1000)
  const abs = Math.abs(diffSeconds)
  if (abs < 10) return "Just now"
  if (abs < 60) return `${abs}s ago`
  if (abs < 3600) return `${Math.round(abs / 60)}m ago`
  if (abs < 86400) return `${Math.round(abs / 3600)}h ago`
  return `${Math.round(abs / 86400)}d ago`
}

export function formatBytes(bytes: number): string {
  const units = ["B", "KB", "MB", "GB", "TB"]
  let value = Math.max(0, bytes)
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit++
  }
  const text =
    unit === 0 || value >= 10 ? Math.round(value).toString() : value.toFixed(1)
  return `${text.replace(/\.0$/, "")} ${units[unit]}`
}

export function formatDuration(durationMs?: number): string {
  if (!durationMs || durationMs <= 0) return "-"
  if (durationMs < 1000) return `${durationMs}ms`
  const seconds = durationMs / 1000
  if (seconds < 60) return `${seconds.toFixed(1)}s`
  const minutes = Math.floor(seconds / 60)
  const rest = Math.round(seconds % 60)
  return `${minutes}m ${rest}s`
}

export function formatDate(value?: string | null): string {
  if (!value) return "-"
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return "-"
  return date.toLocaleDateString(undefined, {
    year: "numeric",
    month: "short",
    day: "2-digit",
  })
}

export function formatDateTime(value?: string | null): string {
  if (!value) return "-"
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return "-"
  return date.toLocaleString(undefined, {
    year: "numeric",
    month: "short",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  })
}

// Per-node values are already rounded to 1 decimal; summing them re-introduces
// float noise (e.g. 30.799999999999997), so round the fleet total the same way.
export function sumTotalMemoryGb(
  nodes: ReadonlyArray<Pick<ClusterNode, "totalMemoryGb">>
): number {
  return (
    Math.round(nodes.reduce((acc, n) => acc + n.totalMemoryGb, 0) * 10) / 10
  )
}

export function formatCommitHash(hash?: string | null, length = 7): string {
  if (!hash) return "untracked"
  const clean = hash.trim()
  if (clean.length <= length) return clean
  return clean.slice(0, length)
}

function normalizeNodeStatus(status: string): NodeStatus {
  if (status === NODE_STATUS.ONLINE) return NODE_STATUS.ONLINE
  if (status === NODE_STATUS.DEGRADED) return NODE_STATUS.DEGRADED
  return NODE_STATUS.OFFLINE
}

export function formatNodeLocation(location?: {
  name?: string
  city?: string
  country?: string
}): { display: string; country: string } {
  if (!location) return { display: "Edge host", country: "Global" }

  const rawCountry = location.country?.trim() || ""
  const rawCity = location.city?.trim() || ""
  const rawName = location.name?.trim() || ""

  if (rawCity && rawCountry) {
    return {
      display: rawCity,
      country: rawCountry,
    }
  }

  if (rawName.includes(",")) {
    const parts = rawName.split(",").map((s) => s.trim())
    const cityPart = parts[0]
    const countryPart = parts[1] || parts[0]
    return {
      display: cityPart,
      country: countryPart,
    }
  }

  return {
    display: rawCity || rawName || rawCountry || "Edge host",
    country: rawCountry || rawName || "Global",
  }
}

export const countryFlag = (code: string) =>
  `/images/flags/${code.toUpperCase()}.png`

export function countryName(code: string): string {
  try {
    return (
      new Intl.DisplayNames(["en"], { type: "region" }).of(
        code.toUpperCase()
      ) ?? code
    )
  } catch {
    return code
  }
}

export function adaptNode(node: ApiNode): ClusterNode {
  const totalMemoryMb = node.memoryTotalMb || 0
  const memoryUsedMb = node.usage?.memoryUsedMb || 0
  const diskTotalGb = node.usage?.diskTotalGb || node.diskTotalGb || 0
  const diskUsedGb = node.usage?.diskUsedGb || 0
  const memoryPercent =
    totalMemoryMb > 0 ? Math.min(100, (memoryUsedMb / totalMemoryMb) * 100) : 0
  const diskPercent =
    diskTotalGb > 0 ? Math.min(100, (diskUsedGb / diskTotalGb) * 100) : 0

  const targetIp = (node.publicIp || node.ipAddress || "").trim()
  // The position is only what the user set. Nothing is looked up or guessed
  // from the IP address; private addresses are labelled as the local network.
  const placed = node.location
  const auto =
    node.locationSource !== "manual" && !placed
      ? countryCentroid(node.locationCountry)
      : null
  const location = placed
    ? {
        code: "CUSTOM",
        name: node.label || placed.city || "Custom location",
        flag: UNKNOWN_FLAG,
        city: node.label || placed.city || undefined,
        lat: placed.latitude,
        lng: placed.longitude,
      }
    : auto && node.locationCountry
      ? {
          code: node.locationCountry.toUpperCase(),
          name: countryName(node.locationCountry),
          flag: countryFlag(node.locationCountry),
          country: countryName(node.locationCountry),
          lat: auto.lat,
          lng: auto.lng,
          automatic: true,
        }
      : isPrivateIp(targetIp)
        ? {
            code: "LOCAL",
            name: node.label || "Local network",
            flag: UNKNOWN_FLAG,
            country: "Local network",
            city: node.label || undefined,
          }
        : {
            code: "UNKNOWN",
            name: node.label || "Location not set",
            flag: UNKNOWN_FLAG,
            city: node.label || undefined,
          }

  return {
    id: node.id,
    name: node.name,
    hostname: node.hostname,
    role:
      node.role === "leader" || node.role === NODE_ROLE.MASTER
        ? NODE_ROLE.MASTER
        : NODE_ROLE.WORKER,
    status: normalizeNodeStatus(node.status),
    ipAddress: node.ipAddress,
    publicIp: node.publicIp || undefined,
    dockerVersion: node.dockerVersion || "unknown",
    agentVersion: node.agentVersion || undefined,
    agentBuild: node.agentBuild,
    os: node.os || "unknown",
    kernelVersion: node.kernelVersion || undefined,
    agentConnected: Boolean(node.agentConnected),
    ingressStatus: node.ingressStatus,
    draining: Boolean(node.draining),
    drained: Boolean(node.drained),
    fugu: node.fugu,
    cpuPercent: Math.round((node.usage?.cpuPercent || 0) * 10) / 10,
    memoryPercent: Math.round(memoryPercent * 10) / 10,
    diskPercent: Math.round(diskPercent * 10) / 10,
    totalCores: node.cpuTotalCores || 0,
    totalMemoryGb: Math.round((totalMemoryMb / 1024) * 10) / 10,
    diskTotalGb: Math.round(diskTotalGb * 10) / 10,
    // Legacy alias of servicesCount, not a container count; kept because
    // ClusterNode still requires the field. Label it "Services" in the UI.
    runningContainers: node.servicesCount || 0,
    servicesCount: node.servicesCount || 0,
    networkRxKbps: node.usage?.networkRxKbps,
    networkTxKbps: node.usage?.networkTxKbps,
    uptime: node.uptime || "-",
    lastHeartbeat: formatRelativeTime(node.lastHeartbeat),
    lastHeartbeatAt: node.lastHeartbeat,
    location,
  }
}

// Stable, deterministic node ordering: the master always leads the fleet,
// the rest follow alphabetically by name. Anything derived from live
// telemetry (CPU%, status) must never factor into this order — sorting by a
// value that changes every poll is what makes rows jump around on refresh.
export function sortNodes<T extends Pick<ClusterNode, "name" | "role">>(
  nodes: T[]
): T[] {
  return [...nodes].sort((a, b) => {
    const aMaster = a.role === NODE_ROLE.MASTER ? 0 : 1
    const bMaster = b.role === NODE_ROLE.MASTER ? 0 : 1
    if (aMaster !== bMaster) return aMaster - bMaster
    return a.name.localeCompare(b.name)
  })
}

export function adaptProject(project: ApiProject): Project {
  const environments = Object.values(PROJECT_ENVIRONMENT)
  const environment = environments.includes(
    project.environment as ProjectEnvironment
  )
    ? (project.environment as ProjectEnvironment)
    : PROJECT_ENVIRONMENT.PRODUCTION

  return {
    id: project.id,
    name: project.name,
    slug: project.slug,
    description: project.description,
    environment,
    servicesCount: project.servicesCount,
    healthyServicesCount: project.healthyServicesCount,
    targetNodeIds: [],
    updatedAt: formatRelativeTime(project.updatedAt),
    createdAt: project.createdAt,
  }
}

function normalizeServiceType(
  type: string,
  options?: { image?: string; repository?: string; composeFile?: string }
): ServiceType {
  const normalizedType = (type || "").trim().toLowerCase()
  const hasComposeFile = Boolean(options?.composeFile?.trim())
  const hasImage = Boolean(options?.image?.trim())
  const hasRepository = Boolean(options?.repository?.trim())

  if (normalizedType === SERVICE_TYPE.EXTERNAL) return SERVICE_TYPE.EXTERNAL
  if (
    normalizedType === SERVICE_TYPE.COMPOSE ||
    normalizedType === "compose" ||
    hasComposeFile
  ) {
    return SERVICE_TYPE.COMPOSE
  }
  if (
    normalizedType === SERVICE_TYPE.IMAGE ||
    normalizedType === "docker-image" ||
    (hasImage && !hasRepository)
  ) {
    return SERVICE_TYPE.IMAGE
  }
  return SERVICE_TYPE.DOCKERFILE
}

export interface NodeMetricsContainerSample {
  service_id?: string
  service_slug?: string
  name?: string
  cpu_percent?: number
  memory_used_mb?: number
  network_rx_kbps?: number
  network_tx_kbps?: number
}

function normalizeContainerName(name?: string): string {
  return (name || "").trim().replace(/^\/+/, "").toLowerCase()
}

export function applyContainerTelemetryToServices(
  services: ProjectService[],
  containers: unknown
): ProjectService[] {
  if (
    !Array.isArray(containers) ||
    containers.length === 0 ||
    services.length === 0
  ) {
    return services
  }

  const samples = containers.filter(
    (item): item is NodeMetricsContainerSample =>
      Boolean(item) && typeof item === "object"
  )
  if (samples.length === 0) return services

  const slugs = new Set(services.map((s) => s.slug.trim().toLowerCase()))
  let changed = false
  const next = services.map((service) => {
    const svcId = service.id.trim().toLowerCase()
    const svcSlug = service.slug.trim().toLowerCase()
    const expectedName = svcSlug ? `tako-app-${svcSlug}` : ""
    const expectedPrefix = expectedName ? `${expectedName}-` : ""

    let own = samples.filter((c) => {
      const sampleId = (c.service_id || "").trim().toLowerCase()
      if (sampleId) return sampleId === svcId
      const sampleSlug = (c.service_slug || "").trim().toLowerCase()
      return sampleSlug !== "" && sampleSlug === svcSlug
    })
    if (own.length === 0 && expectedName) {
      // The slug of an unlabelled container is a guess from its name. The name of another service
      // can start with this one's, so its containers stay out.
      own = samples.filter((c) => {
        const sampleSlug = (c.service_slug || "").trim().toLowerCase()
        if (c.service_id || slugs.has(sampleSlug)) return false
        const containerName = normalizeContainerName(c.name)
        return (
          containerName === expectedName ||
          containerName.startsWith(expectedPrefix)
        )
      })
    }
    if (own.length === 0) return service

    const total = (key: keyof NodeMetricsContainerSample) =>
      own.reduce((sum, c) => sum + (Number(c[key]) || 0), 0)
    const cpuPercent = Math.round(total("cpu_percent") * 10) / 10
    const memoryMb = Math.round(total("memory_used_mb"))
    const networkRxMb = Number((total("network_rx_kbps") / 1024).toFixed(2))
    const networkTxMb = Number((total("network_tx_kbps") / 1024).toFixed(2))

    if (
      service.metrics.cpuPercent === cpuPercent &&
      service.metrics.memoryMb === memoryMb &&
      service.metrics.networkRxMb === networkRxMb &&
      service.metrics.networkTxMb === networkTxMb
    ) {
      return service
    }

    changed = true
    return {
      ...service,
      metrics: {
        ...service.metrics,
        cpuPercent,
        memoryMb,
        networkRxMb,
        networkTxMb,
      },
    }
  })

  return changed ? next : services
}

function normalizeServiceStatus(
  status: string,
  lastDeployment?: string
): ServiceStatus {
  // The service only leaves this state when its first deployment ends.
  if (
    status === "not_deployed" &&
    normalizeDeploymentStatus(lastDeployment) === DEPLOYMENT_STATUS.BUILDING
  ) {
    return SERVICE_STATUS.DEPLOYING
  }
  switch (status) {
    case "healthy":
    case "live":
    case SERVICE_STATUS.RUNNING:
      return SERVICE_STATUS.RUNNING
    case "queued":
    case "building":
    case SERVICE_STATUS.DEPLOYING:
      return SERVICE_STATUS.DEPLOYING
    case SERVICE_STATUS.FAILED:
    case "error":
    case "unhealthy":
      return SERVICE_STATUS.FAILED
    case "not_deployed":
      return SERVICE_STATUS.NOT_DEPLOYED
    case SERVICE_STATUS.MAINTENANCE:
      return SERVICE_STATUS.MAINTENANCE
    default:
      return SERVICE_STATUS.STOPPED
  }
}

// Re-export for callers that import normalization helpers from adapters.
export { normalizeDeploymentStatus }

function adaptSteps(deployment: ApiDeployment): DeploymentPipelineStep[] {
  let raw = deployment.steps
  if (typeof raw === "string") {
    try {
      raw = JSON.parse(raw)
    } catch {
      raw = []
    }
  }
  const steps = Array.isArray(raw) ? raw : []
  return steps.map((step) => {
    const s = step as any
    const durationMs = s.durationMs ?? s.duration_ms
    return {
      name: (s.name ?? "Log") as DeploymentPipelineStep["name"],
      status:
        s.status === DEPLOYMENT_STEP_STATUS.SUCCESS
          ? DEPLOYMENT_STEP_STATUS.SUCCESS
          : s.status === DEPLOYMENT_STEP_STATUS.FAILED
            ? DEPLOYMENT_STEP_STATUS.FAILED
            : s.status === DEPLOYMENT_STEP_STATUS.SKIPPED
              ? DEPLOYMENT_STEP_STATUS.SKIPPED
              : DEPLOYMENT_STEP_STATUS.RUNNING,
      startedAt: s.startedAt ?? s.started_at,
      finishedAt: s.finishedAt ?? s.finished_at,
      durationMs,
      duration: formatDuration(durationMs),
      description: s.logs?.length
        ? stripTerminalCodes(s.logs[s.logs.length - 1])
        : undefined,
    }
  })
}

export function adaptDeployment(deployment: ApiDeployment): DeploymentRecord {
  const d = deployment as any
  const durationMs = d.durationMs ?? d.duration_ms ?? 0
  const startedAt = d.startedAt ?? d.started_at
  const commitHash = d.commitHash ?? d.commit_hash ?? "untracked"
  const commitMessage =
    d.commitMessage ?? d.commit_message ?? "No commit message recorded"

  return {
    id: d.id,
    serviceId: d.serviceId ?? d.service_id ?? "",
    serviceName: d.serviceName ?? d.service_name ?? undefined,
    serviceSlug: d.serviceSlug ?? d.service_slug ?? undefined,
    projectId: d.projectId ?? d.project_id ?? undefined,
    projectName: d.projectName ?? d.project_name ?? undefined,
    nodeId: d.nodeId ?? d.node_id ?? undefined,
    nodeName: d.nodeName ?? d.node_name ?? undefined,
    status: normalizeDeploymentStatus(d.status),
    rawStatus:
      typeof d.status === "string" ? d.status.toLowerCase() : undefined,
    triggerBy: d.author || "system",
    commitHash,
    duration: formatDuration(durationMs),
    startedAt: formatRelativeTime(startedAt),
    startedAtIso: typeof startedAt === "string" ? startedAt : undefined,
    message: commitMessage,
    branch: d.branch,
    author: d.author,
    isRollback: d.status === DEPLOYMENT_STATUS.ROLLED_BACK,
    previewUrl: d.url || undefined,
    steps: adaptSteps(deployment),
    rawLogs: typeof d.logs === "string" ? d.logs : undefined,
  }
}

function emptyDeployment(serviceId: string): DeploymentRecord {
  return {
    id: "",
    serviceId,
    status: "pending",
    triggerBy: "-",
    commitHash: "untracked",
    duration: "-",
    startedAt: "-",
    message: "No deployment has run for this service yet.",
    steps: [],
  }
}

export function adaptDomain(
  domain: ApiDomain,
  serviceSlug: string
): ServiceDomain {
  return {
    id: domain.id,
    domain: domain.domain,
    path: domain.path || "/",
    internalPath: domain.internalPath || "/",
    entryPoint: domain.ssl ? "websecure" : "web",
    https: domain.ssl,
    sslStatus: domain.ssl ? "active" : "pending",
    targetContainer: domain.targetService || `tako-app-${serviceSlug}`,
    targetService: domain.targetService || undefined,
    targetPort: domain.port,
    targetProtocol: "tcp",
    isPrimary: domain.primary,
    createdAt: domain.createdAt,
    authUsers: domain.authUsers,
    certificate: domain.certificate,
  }
}

export function isMaskedConnectionString(value?: string | null): boolean {
  return Boolean(value && value.includes("********"))
}

export function formatHostExposureLabel(publishToHost: boolean): string {
  return publishToHost ? "Public 0.0.0.0" : "Private / localhost"
}

export function adaptTrigger(raw?: string): DeployTrigger {
  return raw === "tag" || raw === "none" ? raw : "push"
}

export function adaptService(service: ApiService): ProjectService {
  const type = normalizeServiceType(service.type, {
    image: service.image,
    repository: service.repository,
    composeFile: service.composeFile,
  })
  const ports = service.ports?.length ? service.ports : []
  const domainDetails = service.domainDetails?.length
    ? service.domainDetails.map((domain) => adaptDomain(domain, service.slug))
    : (service.domains || []).map((domain, index) => ({
        id: `${service.id}-domain-${index}`,
        domain,
        path: "/",
        internalPath: "/",
        entryPoint: "websecure",
        https: true,
        sslStatus: "pending" as const,
        targetContainer: `tako-app-${service.slug}`,
        targetPort: ports[0] || 80,
        targetProtocol: "tcp" as const,
        isPrimary: index === 0,
      }))

  const usage = service.usage

  return {
    id: service.id,
    projectId: service.projectId,
    name: service.name,
    slug: service.slug,
    description: service.repository
      ? service.repository
      : service.image
        ? `Image ${service.image}`
        : service.upstream || "",
    type,
    // No container tells that an external service is down, only its check does.
    status: normalizeServiceStatus(
      type === SERVICE_TYPE.EXTERNAL &&
        service.status === "healthy" &&
        service.health?.state === "down"
        ? "unhealthy"
        : service.status,
      service.lastDeployment?.status
    ),
    targetNodeId: service.nodeId,
    targetNodeName: service.nodeName,
    portMappings: fromApiPortMappings(service),
    containerPort: ports[0],
    publishToHost: service.publishToHost,
    openPorts: service.openPorts,
    envVars: (service.envVars || []).map((item) => ({
      key: item.key,
      value: item.value,
      isSecret: item.isSecret,
    })),
    volumes: normalizeServiceVolumes(service.volumes),
    dockerfileContent: service.dockerfile || "",
    composeContent: service.composeFile || "",
    image: service.image || undefined,
    upstream: service.upstream || undefined,
    databaseType: service.databaseType || undefined,
    databaseVersion: service.databaseVersion || undefined,
    connectionString: service.connectionString || undefined,
    internalConnectionString: service.internalConnectionString || undefined,
    gitRepo: service.repository || "",
    gitBranch: service.branch || "",
    commitHash: service.commitHash || undefined,
    watchPaths: Array.isArray(service.watchPaths)
      ? service.watchPaths.filter(
          (p) => typeof p === "string" && p.trim().length > 0
        )
      : [],
    triggerType: adaptTrigger(service.triggerType),
    tagPattern: service.tagPattern || "",
    oomKills: service.oomKills || undefined,
    pinned: service.pinned || undefined,
    notes: service.notes || undefined,
    containerState: usage?.containerState || undefined,
    containerHealth: usage?.containerHealth || undefined,
    lastOomAt: service.lastOomAt || undefined,
    containerRuntime: service.containers?.length
      ? service.containers
      : undefined,
    health: service.health,
    imageCheck: service.imageCheck,
    icon: service.icon,
    lastDeployment: service.lastDeployment
      ? adaptDeployment(service.lastDeployment)
      : emptyDeployment(service.id),
    metrics: {
      cpuPercent: Math.round((usage?.cpuPercent || 0) * 10) / 10,
      memoryMb: usage?.memoryUsedMb || 0,
      memoryLimitMb: usage?.memoryLimitMb || 0,
      networkRxMb: Number(((usage?.networkRxKbps || 0) / 1024).toFixed(2)),
      networkTxMb: Number(((usage?.networkTxKbps || 0) / 1024).toFixed(2)),
    },
    // The agent starts every container with this one; a Compose file sets its own.
    restartPolicy: type === SERVICE_TYPE.COMPOSE ? undefined : "unless-stopped",
    domains: domainDetails,
    containers: service.composeServices?.length
      ? service.composeServices.map((svc, index) => ({
          name: svc.name,
          isMain: index === 0,
          ports: svc.ports.map((port) => ({ port, protocol: "tcp" as const })),
        }))
      : undefined,
    resourceSpecs: {
      cpuReservation: 0,
      cpuLimit: service.limits?.cpuCores || 0,
      memoryReservationMb: 0,
      memoryLimitMb: service.limits?.memoryMb || 0,
      replicas: service.replicas || 1,
      swapMb: service.limits?.swapMb || 0,
    },
    healthCheck: {
      enabled: Boolean(service.healthCheckPath),
      path: service.healthCheckPath || "",
      port: service.healthCheckPort || ports[0] || 0,
      intervalSec: service.healthCheckInterval || 0,
      timeoutSec: service.healthCheckTimeout || 0,
      retries: service.healthCheckRetries || 0,
    },
    deploymentHistory: service.lastDeployment
      ? [adaptDeployment(service.lastDeployment)]
      : [],
    maintenanceMode: service.maintenanceMode,
    autoRollbackEnabled: service.autoRollbackEnabled,
    autoScaling: service.autoScaling,
    registryId: service.registryId,
    createdAt: service.createdAt,
    updatedAt: service.updatedAt,
  }
}

export function adaptDeploymentLog(
  payload: Record<string, unknown>
): DeploymentLogEntry {
  let message = typeof payload.message === "string" ? payload.message : ""
  const isError = payload.is_error === true || payload.status === "failed"
  let step = typeof payload.step === "string" ? payload.step : "Log"
  let timestamp = new Date().toLocaleTimeString()

  // Parse server logMsg pattern if present: "[15:04:05] [Step] Actual message"
  const prefixMatch = message.match(
    /^\[(\d{2}:\d{2}:\d{2})\]\s+\[([^\]]+)\]\s+([\s\S]*)$/
  )
  if (prefixMatch) {
    timestamp = prefixMatch[1]
    if (step === "Log" || !step) {
      step = prefixMatch[2]
    }
    message = prefixMatch[3]
  }

  return {
    id: `log-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
    timestamp,
    level: isError ? "error" : step === "Live" ? "success" : "info",
    step,
    message: message.trim(),
  }
}

function auditCategory(targetType: string, action: string): AuditCategory {
  const value = `${targetType} ${action}`.toLowerCase()
  if (value.includes("deploy") || value.includes("service")) {
    return "deployment"
  }
  if (value.includes("node") || value.includes("agent")) return "node"
  if (value.includes("project")) return "project"
  if (
    value.includes("user") ||
    value.includes("auth") ||
    value.includes("passkey") ||
    value.includes("session") ||
    value.includes("password")
  ) {
    return "security"
  }
  return "config"
}

/** Actor ids the server gives to work no signed-in user started. */
const NON_USER_ACTORS = new Set(["system", "github", "cli", "anonymous"])

/** `deploy_service` as people read it: "Deploy service". */
export function auditActionLabel(action: string): string {
  const words = action
    .replaceAll("_", " ")
    .replace(/\b(2fa|oom)\b/g, (word) => word.toUpperCase())
    .replace(/\bgithub app\b/g, "GitHub App")
    .replace(/\bgithub\b/g, "GitHub")
    .replace(/\btraefik\b/g, "Traefik")
    .replace(/\bfugu\b/g, "Fugu")
  return words.charAt(0).toUpperCase() + words.slice(1)
}

export function adaptAuditLog(log: ApiAuditLog): AuditLogEntry {
  const metadata = log.metadata || {}
  const details =
    typeof metadata.details === "string"
      ? metadata.details
      : Object.keys(metadata).length > 0
        ? Object.entries(metadata)
            .map(([key, value]) => `${key}: ${String(value)}`)
            .join(", ")
        : log.targetType
          ? `${log.targetType} ${log.targetId || log.targetName || ""}`.trim()
          : "No additional metadata"

  const actorName = log.actor.name || log.actor.email || "system"
  const actorType =
    log.actor.id && !NON_USER_ACTORS.has(log.actor.id)
      ? "user"
      : actorName.toLowerCase().includes("agent")
        ? "agent"
        : "system"

  return {
    id: log.id,
    timestamp: log.timestamp,
    action: log.action,
    category: log.category ?? auditCategory(log.targetType, log.action),
    actor: {
      id: log.actor.id,
      name: actorName,
      email: log.actor.email,
      type: actorType,
    },
    target: log.targetName || log.targetId || log.targetType || "—",
    details,
    status:
      log.status ??
      (/fail|error|denied/i.test(log.action) ? "failure" : "success"),
  }
}

export function adaptUser(user: ApiUser): PlatformUser {
  const role =
    user.role === USER_ROLE.OWNER ||
    user.role === USER_ROLE.ADMIN ||
    user.role === USER_ROLE.MEMBER
      ? user.role
      : USER_ROLE.MEMBER
  return {
    id: user.id,
    name: user.name,
    email: user.email,
    role,
    avatarUrl: user.avatarUrl,
    twoFactorEnabled: Boolean(user.twoFactorEnabled),
    createdAt: user.createdAt,
  }
}

export function adaptRegistry(registry: ApiRegistry): DockerRegistryConfig {
  return {
    id: registry.id,
    name: registry.name,
    serverUrl: registry.serverUrl,
    username: registry.username,
    password: registry.password,
    createdAt: registry.createdAt,
  }
}

export function adaptSnapshot(snapshot: ApiSnapshot): ClusterSnapshot {
  return {
    id: snapshot.id,
    filename: snapshot.filename,
    sizeMb: snapshot.sizeMb,
    sizeBytes: snapshot.sizeBytes,
    checksum: snapshot.checksum,
    status:
      snapshot.status === "completed"
        ? "completed"
        : snapshot.status === "failed"
          ? "failed"
          : "in_progress",
    label: snapshot.label,
    origin: snapshot.origin,
    encrypted: snapshot.encrypted,
    pinned: snapshot.pinned ?? false,
    locked: snapshot.locked,
    locations: snapshot.locations ?? [],
    s3Error: snapshot.s3Error,
    createdAt: formatRelativeTime(snapshot.createdAt),
    takenAt: snapshot.createdAt,
  }
}

import {
  apiDelete,
  apiGet,
  apiPatch,
  apiPost,
  apiPut,
  apiRequest,
  type ApiCronJob,
  type ApiCronRun,
  type ApiService,
} from "@/lib/api"
import { adaptService } from "@/lib/adapters"
import { normalizeRepositoryUrl } from "@/lib/git"
import { toApiPortMappings } from "@/lib/ports"
import { normalizeServiceVolumes } from "@/lib/volumes"
import {
  SERVICE_TYPE,
  type HealthChange,
  type ImageCheck,
  type PortMapping,
  type ProjectService,
  type ServiceBackupConfig,
  type ServiceVolume,
} from "@/types/platform"

export function parseWatchPathsInput(raw: string): string[] {
  return raw
    .split(/[\n,]/)
    .map((entry) => entry.trim())
    .filter((entry) => entry.length > 0)
}

export function formatWatchPathsInput(paths?: string[]): string {
  if (!Array.isArray(paths) || paths.length === 0) return ""
  return paths.join(", ")
}

export interface CreateServiceInput {
  projectId: string
  nodeId: string
  name: string
  slug: string
  type: string
  repository: string
  branch: string
  dockerfile: string
  image: string
  composeFile: string
  ports: number[]
  portMappings?: PortMapping[]
  domains: string[]
  environmentVars: Record<string, string>
  volumes?: ServiceVolume[]
  publishToHost: boolean
  limits: { cpuCores: number; memoryMb: number }
  replicas: number
  registryId?: string
  watchPaths?: string[]
  triggerType?: "push" | "tag"
  tagPattern?: string
}

export interface ServiceMetricPoint {
  timestamp: string
  cpu: number
  memory: number
  memoryPercent?: number
  networkRx: number
  networkTx: number
}

export async function getServices(): Promise<ProjectService[]> {
  const data = await apiGet<ApiService[]>("/services")
  return data.map(adaptService)
}

export async function getService(id: string): Promise<ProjectService> {
  const data = await apiGet<ApiService>(`/services/${id}`)
  return adaptService(data)
}

export async function createService(
  input: CreateServiceInput
): Promise<ProjectService> {
  const payload = {
    projectId: input.projectId,
    nodeId: input.nodeId,
    name: input.name,
    slug: input.slug,
    type: input.type,
    repository: input.repository
      ? normalizeRepositoryUrl(input.repository)
      : "",
    branch: input.branch,
    dockerfile: input.dockerfile,
    image: input.image,
    composeFile: input.composeFile,
    ports: input.ports,
    ...(input.portMappings
      ? { portMappings: toApiPortMappings(input.portMappings) }
      : {}),
    domains: input.domains,
    envVars: Object.entries(input.environmentVars).map(([key, value]) => ({
      key,
      value,
      isSecret: false,
    })),
    ...(input.volumes
      ? { volumes: normalizeServiceVolumes(input.volumes) }
      : {}),
    publishToHost: input.publishToHost,
    // Neither has an effect on a Compose service.
    ...(input.type === SERVICE_TYPE.COMPOSE
      ? {}
      : {
          limits: {
            cpuCores: input.limits.cpuCores,
            memoryMb: input.limits.memoryMb,
            swapMb: 512,
          },
          replicas: input.replicas,
        }),
    registryId: input.registryId,
    ...(input.watchPaths !== undefined ? { watchPaths: input.watchPaths } : {}),
    ...(input.triggerType !== undefined
      ? { triggerType: input.triggerType }
      : {}),
    ...(input.tagPattern !== undefined ? { tagPattern: input.tagPattern } : {}),
  }
  const created = await apiPost<ApiService>("/services", payload)
  return { ...adaptService(created), warning: created.warning }
}

export interface MoveServicePreview {
  fromProjectId: string
  toProjectId: string
  gained: string[]
  lost: string[]
  changed: string[]
}

export interface MoveNodePreview {
  /** Reasons the move is refused, empty when it can go ahead. */
  blockers: string[]
  domains: { domain: string; dns: DomainDnsResult }[]
}

/** Which shared variables a move would add, drop or change. Keys only. */
export function previewMoveService(
  id: string,
  projectId: string
): Promise<MoveServicePreview> {
  return apiGet<MoveServicePreview>(
    `/services/${encodeURIComponent(id)}/move-preview?projectId=${encodeURIComponent(projectId)}`
  )
}

/** Moves a service to another project. Nothing is redeployed. */
export async function moveService(
  id: string,
  projectId: string
): Promise<ProjectService> {
  const moved = await apiPost<ApiService>(
    `/services/${encodeURIComponent(id)}/move`,
    { projectId }
  )
  return adaptService(moved)
}

/** What stands in the way of a move to a node, and where the domains point now. */
export function previewMoveToNode(
  id: string,
  nodeId: string
): Promise<MoveNodePreview> {
  return apiGet<MoveNodePreview>(
    `/services/${encodeURIComponent(id)}/move-node/preview?nodeId=${encodeURIComponent(nodeId)}`
  )
}

/** Starts the deployment that moves a service to another node. */
export async function moveServiceToNode(
  id: string,
  nodeId: string
): Promise<void> {
  await apiPost(`/services/${encodeURIComponent(id)}/move-node`, { nodeId })
}

/** Compares the running image with the registry's. Pulls and deploys nothing. */
export async function checkServiceImage(id: string): Promise<ImageCheck> {
  return apiPost<ImageCheck>(`/services/${encodeURIComponent(id)}/image-check`)
}

/** Uploads a logo that replaces the favicon. */
export async function uploadServiceIcon(id: string, logo: File): Promise<void> {
  await apiRequest(`/services/${encodeURIComponent(id)}/icon`, {
    method: "PUT",
    headers: { "Content-Type": logo.type },
    body: logo,
  })
}

/** Removes the uploaded logo, which brings the favicon back. */
export async function resetServiceIcon(id: string): Promise<void> {
  await apiDelete(`/services/${encodeURIComponent(id)}/icon`)
}

export async function refreshServiceIcon(id: string): Promise<void> {
  await apiPost(`/services/${encodeURIComponent(id)}/icon/refresh`)
}

/** Sets the pin state and/or operator note of a service. Only the fields passed change. */
export async function updateServiceOps(
  id: string,
  ops: { pinned?: boolean; notes?: string }
): Promise<{ pinned: boolean; notes: string }> {
  return apiPatch<{ pinned: boolean; notes: string }>(
    `/services/${encodeURIComponent(id)}/ops`,
    ops
  )
}

export async function updateService(
  id: string,
  updates: Partial<ProjectService> & Record<string, unknown>
): Promise<ProjectService> {
  const payload: Record<string, unknown> = {}
  if (updates.name !== undefined) payload.name = updates.name
  if (updates.slug !== undefined) payload.slug = updates.slug
  if (updates.type !== undefined) payload.type = updates.type
  if (updates.status !== undefined) payload.status = updates.status
  if (updates.gitRepo !== undefined)
    payload.repository = updates.gitRepo
      ? normalizeRepositoryUrl(updates.gitRepo)
      : ""
  if (updates.gitBranch !== undefined) payload.branch = updates.gitBranch
  if (updates.watchPaths !== undefined) payload.watchPaths = updates.watchPaths
  if (updates.triggerType !== undefined)
    payload.triggerType = updates.triggerType
  if (updates.tagPattern !== undefined) payload.tagPattern = updates.tagPattern
  if (updates.dockerfileContent !== undefined)
    payload.dockerfile = updates.dockerfileContent
  if (updates.composeContent !== undefined)
    payload.composeFile = updates.composeContent
  if (updates.image !== undefined) payload.image = updates.image
  if (updates.targetNodeId !== undefined) payload.nodeId = updates.targetNodeId
  if (updates.publishToHost !== undefined)
    payload.publishToHost = updates.publishToHost
  if (updates.autoRollbackEnabled !== undefined)
    payload.autoRollbackEnabled = updates.autoRollbackEnabled
  if (updates.maintenanceMode !== undefined)
    payload.maintenanceMode = updates.maintenanceMode
  if (updates.registryId !== undefined) payload.registryId = updates.registryId

  if (updates.resourceSpecs) {
    payload.limits = {
      cpuCores: updates.resourceSpecs.cpuLimit,
      memoryMb: updates.resourceSpecs.memoryLimitMb,
      swapMb: 512,
    }
  }

  if (updates.envVars) {
    payload.envVars = updates.envVars.map((e) => ({
      key: e.key,
      value: e.value,
      isSecret: Boolean(e.isSecret),
    }))
  }

  if (updates.volumes !== undefined) {
    payload.volumes = normalizeServiceVolumes(updates.volumes)
  }

  if (updates.portMappings) {
    payload.portMappings = toApiPortMappings(updates.portMappings)
  }

  if (updates.domains) {
    payload.domains = updates.domains.map((d) => d.domain)
  }

  const updated = await apiPatch<ApiService>(`/services/${id}`, payload)
  return adaptService(updated)
}

export async function deleteService(id: string): Promise<void> {
  await apiDelete(`/services/${id}`)
}

export async function getServiceCrons(
  serviceId: string
): Promise<ApiCronJob[]> {
  const data = await apiGet<ApiCronJob[]>(`/services/${serviceId}/crons`)
  return data || []
}

export async function createServiceCron(
  serviceId: string,
  cron: { name: string; schedule: string; command: string }
): Promise<ApiCronJob> {
  return apiPost<ApiCronJob>(`/services/${serviceId}/crons`, cron)
}

export async function updateServiceCron(
  serviceId: string,
  cronId: string,
  updates: Partial<ApiCronJob>
): Promise<ApiCronJob> {
  return apiPatch<ApiCronJob>(`/services/${serviceId}/crons/${cronId}`, updates)
}

export async function deleteServiceCron(
  serviceId: string,
  cronId: string
): Promise<void> {
  await apiDelete(`/services/${serviceId}/crons/${cronId}`)
}

export async function triggerServiceCron(
  serviceId: string,
  cronId: string
): Promise<void> {
  await apiPost(`/services/${serviceId}/crons/${cronId}/run`)
}

export async function getServiceCronRuns(
  serviceId: string,
  cronId: string
): Promise<ApiCronRun[]> {
  return apiGet<ApiCronRun[]>(`/services/${serviceId}/crons/${cronId}/runs`)
}

export async function getServiceMetrics(
  serviceId: string,
  range = "1h"
): Promise<ServiceMetricPoint[]> {
  const res = await apiGet<
    ServiceMetricPoint[] | { points?: ServiceMetricPoint[] }
  >(`/services/${encodeURIComponent(serviceId)}/metrics?range=${range}`)
  if (Array.isArray(res)) return res
  if (res && Array.isArray(res.points)) return res.points
  return []
}

export async function getServiceBackups(
  serviceId: string
): Promise<ServiceBackupConfig[]> {
  const cfgs = await apiGet<ServiceBackupConfig[] | ServiceBackupConfig>(
    `/services/${serviceId}/backup`
  )
  if (Array.isArray(cfgs)) return cfgs
  return cfgs ? [cfgs] : []
}

export async function saveServiceBackups(
  serviceId: string,
  configs: ServiceBackupConfig[]
): Promise<ServiceBackupConfig[]> {
  return apiPut<ServiceBackupConfig[]>(`/services/${serviceId}/backup`, configs)
}

export async function triggerServiceBackup(
  serviceId: string,
  planId: string
): Promise<{
  success: boolean
  message: string
  filename?: string
  sizeBytes?: number
}> {
  return apiPost(`/services/${serviceId}/backup`, { backupId: planId })
}

export async function restoreServiceBackup(
  serviceId: string,
  snapshotId: string
): Promise<{ success: boolean; message: string }> {
  return apiPost(`/services/${serviceId}/backup/restore`, { snapshotId })
}

export async function testServiceHealthCheck(
  serviceId: string,
  path: string,
  port: number
): Promise<{
  ok: boolean
  message: string
  latencyMs?: number
  status?: number
}> {
  return apiPost(`/services/${serviceId}/health-check/test`, { path, port })
}

export interface DomainDnsResult {
  status: "resolves_here" | "resolves_elsewhere" | "unresolved"
  resolvedIps: string[]
  record?: string
}

/** Looks the domain up from the server and compares it with the service's node. */
export function checkDomainDns(
  serviceId: string,
  domain: string
): Promise<DomainDnsResult> {
  return apiPost<DomainDnsResult>(
    `/services/${encodeURIComponent(serviceId)}/domains/dns-check`,
    { domain }
  )
}

export interface DomainAuthUser {
  username: string
  /** Empty keeps the password already stored for this username. */
  password: string
}

/** Replaces the users basic auth lets in to a domain. An empty list opens the domain. */
export async function setDomainAuth(
  serviceId: string,
  domain: string,
  users: DomainAuthUser[]
): Promise<void> {
  await apiPut(
    `/services/${encodeURIComponent(serviceId)}/domains/${encodeURIComponent(domain)}/auth`,
    { users }
  )
}

/** Every change of health in the last seven days, oldest first, and the uptime. */
export function getHealthHistory(id: string) {
  return apiGet<{
    uptime24h?: number
    uptime7d?: number
    changes: HealthChange[]
  }>(`/services/${encodeURIComponent(id)}/health-history`)
}

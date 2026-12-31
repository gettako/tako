import { withDeployDrain } from "@/lib/drain"
import {
  DEFAULT_NODE_REMOVAL,
  nodeRemovalQuery,
  type NodeRemovalOptions,
} from "@/lib/node-removal"
import {
  apiDelete,
  apiGet,
  apiPatch,
  apiPost,
  apiPut,
  type ApiNode,
} from "@/lib/api"
import { adaptNode, sortNodes } from "@/lib/adapters"
import { startOta } from "@/services/settings.service"
import type { DomainDnsResult } from "@/services/services.service"
import type { ClusterNode } from "@/types/platform"

export interface RawNodeMetric {
  timestamp: string
  cpu: number
  memory: number
  memoryPercent?: number
  networkRx: number
  networkTx: number
  disk: number
  diskPercent?: number
}

export interface NodeMetricPoint {
  time: string
  cpu: number
  memoryPercent: number
  memoryUsedMb: number
  memoryLimitMb: number
  networkRxKbps: number
  networkTxKbps: number
  diskPercent: number
}

export async function getNodes(): Promise<ClusterNode[]> {
  const data = await apiGet<ApiNode[]>("/nodes")
  // The backend doesn't guarantee a stable order, so sort here once: the
  // master always leads, the rest follow alphabetically by name. Every
  // screen that lists nodes goes through this function, so none of them
  // have to re-sort (or risk sorting by something that changes every poll).
  return sortNodes(data.map(adaptNode))
}

export async function getNode(id: string): Promise<ClusterNode> {
  const data = await apiGet<ApiNode>(`/nodes/${id}`)
  return adaptNode(data)
}

export async function updateNode(
  id: string,
  updates: Partial<ClusterNode>
): Promise<ClusterNode> {
  const payload: Record<string, unknown> = {}
  if (updates.name !== undefined) payload.name = updates.name
  if (updates.status !== undefined) payload.status = updates.status
  if (updates.role !== undefined) payload.role = updates.role
  if (updates.ipAddress !== undefined) payload.ipAddress = updates.ipAddress
  if (updates.publicIp !== undefined) payload.publicIp = updates.publicIp
  if (updates.location) {
    payload.location = {
      country: updates.location.name,
      countryCode: updates.location.code,
      latitude: updates.location.lat,
      longitude: updates.location.lng,
    }
  }

  const data = await apiPatch<ApiNode>(`/nodes/${id}`, payload)
  return adaptNode(data)
}

export async function deleteNode(
  id: string,
  options: NodeRemovalOptions = DEFAULT_NODE_REMOVAL
): Promise<void> {
  await apiDelete(`/nodes/${id}${nodeRemovalQuery(options)}`)
}

/** A token for one new node, or with nodeId for that node only: the machine comes back as it. */
export async function generateEnrollToken(nodeId?: string): Promise<{
  token: string
  caFingerprint: string
}> {
  const data = await apiPost<{ token: string; ca_fingerprint: string }>(
    `/nodes/enroll-token${nodeId ? `?node_id=${encodeURIComponent(nodeId)}` : ""}`
  )
  return { token: data.token, caFingerprint: data.ca_fingerprint }
}

/** Updates one node to the head of main through the checked update; progress is at /system/ota. */
export async function restartNodeAgent(id: string): Promise<void> {
  await startOta([id])
}

export async function upgradeNodeTraefik(
  id: string
): Promise<{ success: boolean; message: string }> {
  return withDeployDrain((force) =>
    apiPost<{ success: boolean; message: string }>(
      `/nodes/${id}/traefik/upgrade${force ? "?force=true" : ""}`,
      {}
    )
  )
}

/** What a node needs free for a deployment to start. 0 is no limit. */
export interface DeployLimits {
  minFreeDiskMb: number
  minFreeMemoryMb: number
}

export async function getDeployLimits(id: string): Promise<DeployLimits> {
  return apiGet<DeployLimits>(`/nodes/${id}/deploy-limits`)
}

export async function setDeployLimits(
  id: string,
  limits: DeployLimits
): Promise<DeployLimits> {
  return apiPut<DeployLimits>(`/nodes/${id}/deploy-limits`, limits)
}

/** A Markdown report about the node. */
export async function getNodeReport(id: string): Promise<string> {
  return (await apiGet<{ report: string }>(`/nodes/${id}/diagnostics`)).report
}

/** What listens on port 80 or 443 of a node. */
export interface PortOwner {
  port: number
  name: string
  container: boolean
}

export async function getIngressPorts(id: string): Promise<PortOwner[]> {
  return apiGet<PortOwner[]>(`/nodes/${id}/ingress-ports`)
}

export interface PruneNodeDiskResult {
  spaceReclaimedBytes: number
  imagesDeleted: number
  buildCacheDeletedBytes: number
}

export async function pruneNodeDisk(id: string): Promise<PruneNodeDiskResult> {
  return apiPost<PruneNodeDiskResult>(`/nodes/${id}/prune`, {
    pruneBuildCache: true,
  })
}

/** Bytes, as `docker system df` counts them. */
export interface DiskUsage {
  images: number
  containers: number
  volumes: number
  buildCache: number
  /** Of all containers; -1 when they were not measured. */
  logs: number
  /** The part of the build cache that a prune can remove. */
  prunable: number
}

export async function getDiskUsage(id: string): Promise<DiskUsage> {
  return apiGet<DiskUsage>(`/nodes/${id}/disk-usage`)
}

export async function getNodeMetrics(
  nodeId: string,
  range = "1h",
  nodeMemoryMb = 8192
): Promise<NodeMetricPoint[]> {
  const res = await apiGet<RawNodeMetric[]>(
    `/metrics?nodeId=${encodeURIComponent(nodeId)}&range=${range}`
  )

  if (!Array.isArray(res) || res.length === 0) {
    return []
  }

  return res.map((p) => {
    const memoryUsedMb = p.memory ?? 0
    const memoryLimitMb = nodeMemoryMb || 8192
    const memoryPercent =
      p.memoryPercent ??
      Math.min(100, Math.round((memoryUsedMb / memoryLimitMb) * 100))

    return {
      time: p.timestamp,
      cpu: Math.min(100, Math.max(0, p.cpu ?? 0)),
      memoryPercent,
      memoryUsedMb,
      memoryLimitMb,
      networkRxKbps: p.networkRx ?? 0,
      networkTxKbps: p.networkTx ?? 0,
      diskPercent: Math.min(100, Math.max(0, p.diskPercent ?? p.disk ?? 0)),
    }
  })
}

/** Leave latitude and longitude out to change only the label. */
export interface NodeLocationInput {
  latitude?: number
  longitude?: number
  city?: string
}

/** Places a node on the map. Admin only. */
export async function setNodeLocation(
  id: string,
  location: NodeLocationInput
): Promise<ClusterNode> {
  const updated = await apiPut<ApiNode>(`/nodes/${id}/location`, location)
  return adaptNode(updated)
}

/** Takes a node off the map. Admin only. */
export async function clearNodeLocation(id: string): Promise<ClusterNode> {
  const updated = await apiDelete<ApiNode>(`/nodes/${id}/location`)
  return adaptNode(updated)
}

export interface DrainService {
  id: string
  name: string
  projectId: string
  /** Reasons it stays on the node, empty when it moves. */
  blockers: string[]
  /** The deployment that moves it, once started. */
  deploymentId?: string
}

/** What would happen to each service when the node is emptied to another one. */
export function previewDrain(id: string, targetNodeId: string) {
  return apiGet<{
    services: DrainService[]
    domains: { domain: string; dns: DomainDnsResult }[]
  }>(
    `/nodes/${encodeURIComponent(id)}/drain/preview?targetNodeId=${encodeURIComponent(targetNodeId)}`
  )
}

/** Stops new deployments to the node and, with a target, moves its services there. */
export async function drainNode(
  id: string,
  targetNodeId: string
): Promise<DrainService[]> {
  const result = await apiPost<{ services: DrainService[] }>(
    `/nodes/${encodeURIComponent(id)}/drain`,
    { targetNodeId }
  )
  return result.services
}

export async function undrainNode(id: string): Promise<void> {
  await apiDelete(`/nodes/${encodeURIComponent(id)}/drain`)
}

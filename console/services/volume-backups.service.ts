import {
  apiDelete,
  apiGet,
  apiPost,
  apiPut,
  type ApiVolumeBackup,
  type ApiVolumeBackupConfig,
} from "@/lib/api"
import type { VolumeBackup, VolumeBackupConfig } from "@/types/platform"

export interface VolumeBackupConfigInput {
  volumeSource: string
  volumeTarget: string
  volumeType: "volume" | "bind"
  enabled: boolean
  cronSchedule: string
  retentionCount: number
  destinationBucketId: string
  prefix: string
}

export interface TriggerVolumeBackupInput {
  configId?: string
  volumeSource?: string
  volumeTarget?: string
  volumeType?: "volume" | "bind"
  destinationBucketId?: string
  prefix?: string
}

function adaptVolumeBackupConfig(
  raw: ApiVolumeBackupConfig
): VolumeBackupConfig {
  return {
    id: raw.id,
    serviceId: raw.serviceId,
    volumeSource: raw.volumeSource,
    volumeTarget: raw.volumeTarget,
    volumeType: raw.volumeType === "bind" ? "bind" : "volume",
    enabled: Boolean(raw.enabled),
    cronSchedule: raw.cronSchedule || "0 3 * * *",
    retentionCount: raw.retentionCount || 7,
    destinationBucketId: raw.destinationBucketId || "",
    prefix: raw.prefix || "",
    lastBackupAt: raw.lastBackupAt || "",
    lastBackupStatus: raw.lastBackupStatus || "",
    createdAt: raw.createdAt,
    updatedAt: raw.updatedAt,
  }
}

function adaptVolumeBackup(raw: ApiVolumeBackup): VolumeBackup {
  return {
    id: raw.id,
    serviceId: raw.serviceId,
    configId: raw.configId || "",
    volumeSource: raw.volumeSource,
    volumeTarget: raw.volumeTarget,
    volumeType: raw.volumeType === "bind" ? "bind" : "volume",
    filename: raw.filename,
    s3Key: raw.s3Key || "",
    destinationBucketId: raw.destinationBucketId || "",
    sizeBytes: Number(raw.sizeBytes) || 0,
    checksum: raw.checksum || "",
    status: raw.status || "completed",
    storageSource: raw.storageSource || "local",
    errorMessage: raw.errorMessage,
    createdAt: raw.createdAt,
    completedAt: raw.completedAt,
  }
}

export function formatBackupBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B"
  if (bytes < 1024) return `${bytes} B`
  const kb = bytes / 1024
  if (kb < 1024) return `${kb.toFixed(1)} KB`
  const mb = kb / 1024
  if (mb < 1024) return `${mb.toFixed(1)} MB`
  const gb = mb / 1024
  return `${gb.toFixed(2)} GB`
}

export async function getVolumeBackupConfigs(
  serviceId: string
): Promise<VolumeBackupConfig[]> {
  const data = await apiGet<ApiVolumeBackupConfig[]>(
    `/services/${encodeURIComponent(serviceId)}/volume-backups/configs`
  )
  return Array.isArray(data) ? data.map(adaptVolumeBackupConfig) : []
}

export async function createVolumeBackupConfig(
  serviceId: string,
  input: VolumeBackupConfigInput
): Promise<VolumeBackupConfig> {
  const data = await apiPost<ApiVolumeBackupConfig>(
    `/services/${encodeURIComponent(serviceId)}/volume-backups/configs`,
    input
  )
  return adaptVolumeBackupConfig(data)
}

export async function updateVolumeBackupConfig(
  serviceId: string,
  configId: string,
  input: VolumeBackupConfigInput
): Promise<VolumeBackupConfig> {
  const data = await apiPut<ApiVolumeBackupConfig>(
    `/services/${encodeURIComponent(serviceId)}/volume-backups/configs/${encodeURIComponent(configId)}`,
    input
  )
  return adaptVolumeBackupConfig(data)
}

export async function deleteVolumeBackupConfig(
  serviceId: string,
  configId: string
): Promise<void> {
  await apiDelete(
    `/services/${encodeURIComponent(serviceId)}/volume-backups/configs/${encodeURIComponent(configId)}`
  )
}

export async function getVolumeBackups(
  serviceId: string
): Promise<VolumeBackup[]> {
  const data = await apiGet<ApiVolumeBackup[]>(
    `/services/${encodeURIComponent(serviceId)}/volume-backups`
  )
  return Array.isArray(data) ? data.map(adaptVolumeBackup) : []
}

export async function triggerVolumeBackup(
  serviceId: string,
  input: TriggerVolumeBackupInput
): Promise<VolumeBackup> {
  const data = await apiPost<ApiVolumeBackup>(
    `/services/${encodeURIComponent(serviceId)}/volume-backups/trigger`,
    input
  )
  return adaptVolumeBackup(data)
}

export async function restoreVolumeBackup(
  serviceId: string,
  backupId: string
): Promise<VolumeBackup> {
  const data = await apiPost<ApiVolumeBackup>(
    `/services/${encodeURIComponent(serviceId)}/volume-backups/${encodeURIComponent(backupId)}/restore`,
    {}
  )
  return adaptVolumeBackup(data)
}

export async function deleteVolumeBackup(
  serviceId: string,
  backupId: string
): Promise<void> {
  await apiDelete(
    `/services/${encodeURIComponent(serviceId)}/volume-backups/${encodeURIComponent(backupId)}`
  )
}

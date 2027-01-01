import { withDeployDrain } from "@/lib/drain"
import {
  apiDelete,
  apiGet,
  apiPatch,
  apiPost,
  apiPut,
  apiRequest,
  type ApiAlertRule,
  type ApiAlerts,
  type ApiBackupStatus,
  type ApiRegistry,
  type ApiSnapshot,
  type ApiOtaRun,
  type ApiChannel,
  type ApiChannelInfo,
  type ApiSystemDatabase,
  type ApiSystemVersion,
  type ApiUser,
} from "@/lib/api"
import { randomHex } from "@/lib/random"
import { adaptRegistry, adaptSnapshot, adaptUser } from "@/lib/adapters"
import type {
  BackupScheduleConfig,
  ClusterSnapshot,
  DockerRegistryConfig,
  GitProviderConfig,
  PlatformSettings,
  PlatformUser,
  PlatformUserInvite,
  S3BucketConfig,
  SyncedGitRepo,
} from "@/types/platform"

export async function getSettings(): Promise<Record<string, unknown>> {
  return apiGet<Record<string, unknown>>("/settings")
}

export async function persistSetting(
  key: string,
  value: unknown
): Promise<void> {
  await apiPut(`/settings/${encodeURIComponent(key)}`, { value })
}

export async function updateSettings(
  updates: Partial<PlatformSettings>
): Promise<void> {
  if (updates.s3Buckets) {
    await persistSetting(
      "s3_buckets",
      updates.s3Buckets.map((bucket) => ({
        id: bucket.id,
        name: bucket.name,
        endpoint: bucket.endpoint,
        bucket: bucket.bucket,
        region: bucket.region,
        accessKeyId: bucket.accessKey,
        secretAccessKey: bucket.secretKey,
        forcePathStyle: bucket.forcePathStyle,
        isDefault: bucket.isDefault,
      }))
    )
  }

  if (updates.backupSchedule) {
    await persistSetting("backup_schedule", {
      ...updates.backupSchedule,
      frequency: updates.backupSchedule.enabled
        ? updates.backupSchedule.frequency
        : "disabled",
    })
  }

  await persistSetting("platform_settings", updates)
}

/** `warning` is set when the server could not read the bucket, so some are missing. */
export async function getSnapshots(): Promise<{
  snapshots: ClusterSnapshot[]
  warning: string
}> {
  let warning = ""
  const data = await apiRequest<ApiSnapshot[]>(
    "/backups/snapshots",
    {},
    (headers) => (warning = headers.get("X-Tako-Warning") ?? "")
  )
  return { snapshots: data.map(adaptSnapshot), warning }
}

export async function getBackupStatus(): Promise<ApiBackupStatus> {
  return apiGet<ApiBackupStatus>("/backups/status")
}

export async function createSnapshot(): Promise<ClusterSnapshot> {
  const data = await apiPost<{ snapshot?: ApiSnapshot } | ApiSnapshot>(
    "/backups/snapshot"
  )
  const raw =
    data && "snapshot" in data && data.snapshot
      ? data.snapshot
      : (data as ApiSnapshot)
  return adaptSnapshot(raw)
}

export async function restoreSnapshot(request: {
  snapshotId: string
  identity?: string
}): Promise<void> {
  await apiPost("/backups/restore", request)
}

export function getSnapshotEncryption() {
  return apiGet<{ recipient: string }>("/backups/snapshot-encryption")
}

export function setSnapshotEncryption(recipient: string) {
  return apiPut<{ recipient: string }>("/backups/snapshot-encryption", {
    recipient,
  })
}

export function generateSnapshotKey() {
  return apiPost<{ identity: string; recipient: string }>(
    "/backups/snapshot-encryption/key"
  )
}

export async function deleteSnapshot(snapshotId: string): Promise<void> {
  await apiDelete(`/backups/snapshots/${encodeURIComponent(snapshotId)}`)
}

export async function pinSnapshot(
  snapshotId: string,
  pinned: boolean
): Promise<void> {
  await apiPatch(`/backups/snapshots/${encodeURIComponent(snapshotId)}`, {
    pinned,
  })
}

export async function updateBackupSchedule(
  schedule: Partial<BackupScheduleConfig>
): Promise<void> {
  await persistSetting("backup_schedule", schedule)
}

export async function getRegistries(): Promise<DockerRegistryConfig[]> {
  const data = await apiGet<ApiRegistry[]>("/registries")
  return data.map(adaptRegistry)
}

export async function addDockerRegistry(
  registry: Omit<DockerRegistryConfig, "id" | "createdAt" | "updatedAt">
): Promise<DockerRegistryConfig> {
  const data = await apiPost<ApiRegistry>("/registries", {
    name: registry.name,
    serverUrl: registry.serverUrl,
    username: registry.username,
    password: registry.password,
  })
  return adaptRegistry(data)
}

export async function deleteDockerRegistry(id: string): Promise<void> {
  await apiDelete(`/registries/${id}`)
}

export async function getUsers(): Promise<PlatformUser[]> {
  const data = await apiGet<ApiUser[]>("/auth/users")
  return data.map(adaptUser)
}

export async function getUserInvites(): Promise<PlatformUserInvite[]> {
  const { user_invites: invites } = await getSettings()
  return Array.isArray(invites) ? invites : []
}

export async function addUserInvite(
  email: string,
  role: string,
  expiryDays: number = 7
): Promise<PlatformUserInvite> {
  const token = "inv_" + randomHex(24)
  const now = new Date()
  const expires = new Date(now.getTime() + expiryDays * 24 * 60 * 60 * 1000)
  const newInvite: PlatformUserInvite = {
    id: "inv-" + Date.now(),
    email,
    role: role as any,
    token,
    expiresAt: expires.toISOString(),
    createdAt: now.toISOString(),
  }
  await persistSetting("user_invites", [...(await getUserInvites()), newInvite])
  return newInvite
}

/** The part after # never reaches a server, so the token is in no access log. */
export const inviteUrl = (token: string) =>
  `${window.location.origin}/invite#token=${token}`

export const sendUserInvite = (id: string) =>
  apiPost<void>(`/auth/invites/${encodeURIComponent(id)}/email`, {
    consoleUrl: window.location.origin,
  })

export async function revokeUserInvite(id: string): Promise<void> {
  const invites = await getUserInvites()
  await persistSetting(
    "user_invites",
    invites.filter((invite) => invite.id !== id)
  )
}

export async function updateUserRole(id: string, role: string): Promise<void> {
  await apiPut(`/auth/users/${id}/role`, { role })
}

export async function deleteUser(id: string): Promise<void> {
  await apiDelete(`/auth/users/${id}`)
}

export async function getGitProviders(): Promise<GitProviderConfig[]> {
  try {
    return await apiGet<GitProviderConfig[]>("/git/providers")
  } catch {
    return []
  }
}

/**
 * Every provider is an account of the one GitHub App, so this disconnects them
 * all. The server clears the providers and repositories itself.
 */
export async function disconnectGitProvider(id: string): Promise<void> {
  await apiDelete("/github/app")
  const { git_providers: stored } = await getSettings()
  if (Array.isArray(stored) && stored.some((p) => p?.id === id)) {
    throw new Error("The GitHub App is still connected. Try again.")
  }
}

export async function getSyncedRepos(): Promise<SyncedGitRepo[]> {
  try {
    return await apiGet<SyncedGitRepo[]>("/git/repos")
  } catch {
    return []
  }
}

export async function syncGitRepos(): Promise<SyncedGitRepo[]> {
  return apiPost<SyncedGitRepo[]>("/git/repos/sync", {})
}

export async function toggleRepoAutoDeploy(
  id: string,
  autoDeploy: boolean
): Promise<void> {
  await apiPost(`/git/repos/${id}/auto-deploy`, { autoDeploy })
}

export async function getSystemVersion(): Promise<ApiSystemVersion> {
  return apiGet<ApiSystemVersion>("/system/version")
}

export async function getSystemDatabase(): Promise<ApiSystemDatabase> {
  return apiGet<ApiSystemDatabase>("/system/database")
}

export async function checkSystemVersion(): Promise<ApiSystemVersion> {
  return apiPost<ApiSystemVersion>("/system/version/check", {})
}

export async function getOtaRun(): Promise<ApiOtaRun | null> {
  const res = await apiGet<{ run: ApiOtaRun | null }>("/system/ota")
  return res.run
}

/** Starts the ordered cluster update, over nodeIds or every node when empty; the server answers 409 up_to_date when there is nothing to do. */
export async function startOta(nodeIds: string[] = []): Promise<ApiOtaRun> {
  const res = await withDeployDrain((force) =>
    apiPost<{ run: ApiOtaRun }>(`/system/ota${force ? "?force=true" : ""}`, {
      nodeIds,
    })
  )
  return res.run
}

export async function getChannelInfo(): Promise<ApiChannelInfo> {
  return apiGet<ApiChannelInfo>("/system/channel")
}

/** Moves every node to channel after a labelled snapshot; confirm is needed for stable to nightly. */
export async function switchChannel(
  channel: ApiChannel,
  confirm = false
): Promise<ApiOtaRun> {
  const res = await withDeployDrain((force) =>
    apiPost<{ run: ApiOtaRun }>(
      `/system/channel${force ? "?force=true" : ""}`,
      {
        channel,
        confirm,
      }
    )
  )
  return res.run
}

export async function testS3Bucket(
  bucket: Partial<S3BucketConfig>
): Promise<{ ok: boolean; message: string }> {
  const res = await apiPost<{ ok: boolean; message: string; error?: string }>(
    "/settings/s3/test",
    {
      endpoint: bucket.endpoint,
      bucket: bucket.bucket,
      region: bucket.region,
      accessKey: bucket.accessKey,
      secretKey: bucket.secretKey,
      forcePathStyle: bucket.forcePathStyle,
    }
  )
  return { ok: res.ok, message: res.message || res.error || "" }
}

export async function getAlerts(): Promise<ApiAlerts> {
  return apiGet<ApiAlerts>("/alerts")
}

export async function saveAlertRules(
  rules: ApiAlertRule[]
): Promise<ApiAlerts> {
  return apiPut<ApiAlerts>("/alerts/rules", { rules })
}

export interface MailServer {
  /** Empty when email is off. */
  host: string
  port: number
  user: string
  from: string
}

export type ShownMailServer = MailServer & { hasPassword: boolean }

export const getMailServer = () =>
  apiGet<ShownMailServer>("/settings/mail-server")

/** An empty password keeps the stored one. An empty host turns email off. */
export const saveMailServer = (mail: MailServer & { password: string }) =>
  apiPut<ShownMailServer>("/settings/mail-server", mail)

/** ok only when every configured channel took the test alert. */
export async function testNotifications(
  config?: Record<string, unknown>
): Promise<{ ok: boolean; error?: string }> {
  try {
    const { results = [] } = await apiPost<{
      results?: { channel: string; ok: boolean; error?: string }[]
    }>("/settings/notifications/test", config || {})
    const failed = results.filter((result) => !result.ok)
    if (failed.length === 0) return { ok: true }
    const took = results.filter((result) => result.ok).map((r) => r.channel)
    return {
      ok: false,
      error: [
        took.length > 0 && `Delivered to ${took.join(", ")}.`,
        ...failed.map((r) => `Not delivered to ${r.channel}: ${r.error}`),
      ]
        .filter(Boolean)
        .join(" "),
    }
  } catch (err) {
    return {
      ok: false,
      error:
        err instanceof Error ? err.message : "Failed to send test notification",
    }
  }
}

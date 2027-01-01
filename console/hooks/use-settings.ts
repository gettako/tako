"use client"

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import {
  addDockerRegistry,
  addUserInvite,
  checkSystemVersion,
  createSnapshot,
  deleteDockerRegistry,
  deleteSnapshot,
  deleteUser,
  disconnectGitProvider,
  getAlerts,
  getBackupStatus,
  getGitProviders,
  getOtaRun,
  getRegistries,
  getSettings,
  getSnapshots,
  getSyncedRepos,
  getSystemDatabase,
  getSystemVersion,
  getUserInvites,
  getUsers,
  pinSnapshot,
  restoreSnapshot,
  revokeUserInvite,
  saveAlertRules,
  sendUserInvite,
  syncGitRepos,
  testNotifications,
  toggleRepoAutoDeploy,
  updateBackupSchedule,
  updateSettings,
  updateUserRole,
} from "@/services/settings.service"
import type { ApiAlertRule, ApiOtaRun } from "@/lib/api"
import { isOtaRunning } from "@/lib/ota"
import type {
  BackupScheduleConfig,
  DockerRegistryConfig,
  PlatformSettings,
  PlatformUserInvite,
} from "@/types/platform"

export const settingsKeys = {
  all: ["settings"] as const,
  list: (filters?: object) => [...settingsKeys.all, "list", filters] as const,
  detail: (id: string) => [...settingsKeys.all, "detail", id] as const,
  alerts: () => [...settingsKeys.all, "alerts"] as const,
  snapshots: () => [...settingsKeys.all, "snapshots"] as const,
  registries: () => [...settingsKeys.all, "registries"] as const,
  users: () => [...settingsKeys.all, "users"] as const,
  invites: () => [...settingsKeys.all, "invites"] as const,
  gitProviders: () => [...settingsKeys.all, "gitProviders"] as const,
  syncedRepos: () => [...settingsKeys.all, "syncedRepos"] as const,
  systemVersion: () => [...settingsKeys.all, "systemVersion"] as const,
  systemDatabase: () => [...settingsKeys.all, "systemDatabase"] as const,
  otaRun: () => [...settingsKeys.all, "otaRun"] as const,
}

export function useSettings() {
  return useQuery({
    queryKey: settingsKeys.detail("current"),
    queryFn: () => getSettings(),
  })
}

export function useUpdateSettings() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (updates: Partial<PlatformSettings>) => updateSettings(updates),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: settingsKeys.all })
    },
  })
}

export function useSnapshots() {
  return useQuery({
    queryKey: settingsKeys.snapshots(),
    queryFn: () => getSnapshots(),
  })
}

export function useBackupStatus() {
  return useQuery({
    queryKey: [...settingsKeys.snapshots(), "status"],
    queryFn: () => getBackupStatus(),
    refetchInterval: 60_000,
  })
}

export function useCreateSnapshot() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: () => createSnapshot(),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: settingsKeys.snapshots() })
    },
  })
}

export function useDeleteSnapshot() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (id: string) => deleteSnapshot(id),
    // After a partial failure one copy is gone too.
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: settingsKeys.snapshots() }),
  })
}

export function usePinSnapshot() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: ({ id, pinned }: { id: string; pinned: boolean }) =>
      pinSnapshot(id, pinned),
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: settingsKeys.snapshots() }),
  })
}

export function useRestoreSnapshot() {
  return useMutation({
    mutationFn: restoreSnapshot,
    gcTime: 0,
  })
}

export function useUpdateBackupSchedule() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (schedule: Partial<BackupScheduleConfig>) =>
      updateBackupSchedule(schedule),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: settingsKeys.all })
    },
  })
}

export function useRegistries() {
  return useQuery({
    queryKey: settingsKeys.registries(),
    queryFn: () => getRegistries(),
  })
}

export function useAddRegistry() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (
      registry: Omit<DockerRegistryConfig, "id" | "createdAt" | "updatedAt">
    ) => addDockerRegistry(registry),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: settingsKeys.registries() })
    },
  })
}

export function useDeleteRegistry() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (id: string) => deleteDockerRegistry(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: settingsKeys.registries() })
    },
  })
}

export function useUsers() {
  return useQuery({
    queryKey: settingsKeys.users(),
    queryFn: () => getUsers(),
  })
}

export function useUserInvites() {
  return useQuery({
    queryKey: settingsKeys.invites(),
    queryFn: () => getUserInvites(),
  })
}

export function useAddUserInvite() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: ({
      email,
      role,
      expiryDays,
    }: {
      email: string
      role: string
      expiryDays?: number
    }) => addUserInvite(email, role, expiryDays),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: settingsKeys.invites() })
    },
  })
}

export function useSendUserInvite() {
  return useMutation({
    mutationFn: (invite: PlatformUserInvite) => sendUserInvite(invite.id),
  })
}

export function useRevokeUserInvite() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (id: string) => revokeUserInvite(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: settingsKeys.invites() })
    },
  })
}

export function useUpdateUserRole() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: ({ id, role }: { id: string; role: string }) =>
      updateUserRole(id, role),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: settingsKeys.users() })
    },
  })
}

export function useDeleteUser() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (id: string) => deleteUser(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: settingsKeys.users() })
    },
  })
}

export function useGitProviders() {
  return useQuery({
    queryKey: settingsKeys.gitProviders(),
    queryFn: () => getGitProviders(),
  })
}

export function useDisconnectGitProvider() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (id: string) => disconnectGitProvider(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: settingsKeys.gitProviders() })
    },
  })
}

export function useSyncedRepos() {
  return useQuery({
    queryKey: settingsKeys.syncedRepos(),
    queryFn: () => getSyncedRepos(),
  })
}

export function useSyncGitRepos() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: () => syncGitRepos(),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: settingsKeys.syncedRepos() })
    },
  })
}

export function useToggleRepoAutoDeploy() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: ({ id, autoDeploy }: { id: string; autoDeploy: boolean }) =>
      toggleRepoAutoDeploy(id, autoDeploy),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: settingsKeys.syncedRepos() })
    },
  })
}

export function useSystemVersion() {
  return useQuery({
    queryKey: settingsKeys.systemVersion(),
    queryFn: () => getSystemVersion(),
  })
}

export function useSystemDatabase() {
  return useQuery({
    queryKey: settingsKeys.systemDatabase(),
    queryFn: () => getSystemDatabase(),
    staleTime: 60_000,
  })
}

export function useCheckSystemVersion() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: () => checkSystemVersion(),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: settingsKeys.systemVersion(),
      })
    },
  })
}

/**
 * The latest update of the cluster, followed while it runs. It lives on the server, so every page
 * and tab sees an update it did not start. The control plane restarts during the master's step:
 * a failed poll then means reconnecting, and the run still counts as running.
 */
export function useOtaRun() {
  const queryClient = useQueryClient()
  const query = useQuery({
    queryKey: settingsKeys.otaRun(),
    queryFn: () => getOtaRun(),
    staleTime: 0,
    retry: false,
    refetchInterval: ({ state }) =>
      isOtaRunning(state.data) || state.status === "error" ? 3000 : false,
  })
  const run = query.data ?? null

  return {
    run,
    running: isOtaRunning(run),
    /** The server has not said yet whether an update runs. */
    unknown: query.isPending,
    reconnecting: isOtaRunning(run) && query.isError,
    /** Shows the run a start request returned, without waiting for the next poll. */
    setRun: async (next: ApiOtaRun) => {
      await queryClient.cancelQueries({ queryKey: settingsKeys.otaRun() })
      queryClient.setQueryData(settingsKeys.otaRun(), next)
    },
  }
}

/** The server says when other alerts fire. Failed deliveries are only read by polling. */
export function useAlerts({ poll = false } = {}) {
  return useQuery({
    queryKey: settingsKeys.alerts(),
    queryFn: () => getAlerts(),
    refetchInterval: poll && 60_000,
  })
}

export function useSaveAlertRules() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (rules: ApiAlertRule[]) => saveAlertRules(rules),
    onSuccess: (alerts) =>
      queryClient.setQueryData(settingsKeys.alerts(), alerts),
  })
}

export function useTestNotifications() {
  return useMutation({
    mutationFn: (config?: Record<string, unknown>) => testNotifications(config),
  })
}

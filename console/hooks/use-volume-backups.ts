"use client"

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import {
  createVolumeBackupConfig,
  deleteVolumeBackup,
  deleteVolumeBackupConfig,
  getVolumeBackupConfigs,
  getVolumeBackups,
  restoreVolumeBackup,
  triggerVolumeBackup,
  updateVolumeBackupConfig,
  type TriggerVolumeBackupInput,
  type VolumeBackupConfigInput,
} from "@/services/volume-backups.service"

export const volumeBackupKeys = {
  all: ["volume-backups"] as const,
  configs: (serviceId: string) =>
    [...volumeBackupKeys.all, "configs", serviceId] as const,
  history: (serviceId: string) =>
    [...volumeBackupKeys.all, "history", serviceId] as const,
}

export function useVolumeBackupConfigs(serviceId: string, enabled = true) {
  return useQuery({
    queryKey: volumeBackupKeys.configs(serviceId),
    queryFn: () => getVolumeBackupConfigs(serviceId),
    enabled: Boolean(serviceId) && enabled,
  })
}

export function useVolumeBackups(serviceId: string, enabled = true) {
  return useQuery({
    queryKey: volumeBackupKeys.history(serviceId),
    queryFn: () => getVolumeBackups(serviceId),
    enabled: Boolean(serviceId) && enabled,
    refetchInterval: (query) => {
      const list = query.state.data
      if (!Array.isArray(list)) return false
      const hasInFlight = list.some(
        (b) => b.status === "running" || b.status === "restoring"
      )
      return hasInFlight ? 4000 : false
    },
  })
}

export function useCreateVolumeBackupConfig(serviceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (input: VolumeBackupConfigInput) =>
      createVolumeBackupConfig(serviceId, input),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: volumeBackupKeys.configs(serviceId),
      })
    },
  })
}

export function useUpdateVolumeBackupConfig(serviceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({
      configId,
      input,
    }: {
      configId: string
      input: VolumeBackupConfigInput
    }) => updateVolumeBackupConfig(serviceId, configId, input),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: volumeBackupKeys.configs(serviceId),
      })
    },
  })
}

export function useDeleteVolumeBackupConfig(serviceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (configId: string) =>
      deleteVolumeBackupConfig(serviceId, configId),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: volumeBackupKeys.configs(serviceId),
      })
    },
  })
}

export function useTriggerVolumeBackup(serviceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (input: TriggerVolumeBackupInput) =>
      triggerVolumeBackup(serviceId, input),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: volumeBackupKeys.history(serviceId),
      })
      queryClient.invalidateQueries({
        queryKey: volumeBackupKeys.configs(serviceId),
      })
    },
  })
}

export function useRestoreVolumeBackup(serviceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (backupId: string) => restoreVolumeBackup(serviceId, backupId),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: volumeBackupKeys.history(serviceId),
      })
      queryClient.invalidateQueries({ queryKey: ["services"] })
    },
  })
}

export function useDeleteVolumeBackup(serviceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (backupId: string) => deleteVolumeBackup(serviceId, backupId),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: volumeBackupKeys.history(serviceId),
      })
    },
  })
}

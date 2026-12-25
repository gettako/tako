"use client"

import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"
import {
  cancelDeploy,
  getDeployment,
  getDeploymentLogs,
  getDeploymentQueue,
  getRecentDeployments,
  DEPLOYMENT_PAGE_SIZE,
  getServiceDeployments,
  getServiceLogs,
  triggerDeploy,
  triggerRollback,
} from "@/services/deployments.service"
import { DEPLOYMENT_STATUS, type DeploymentRecord } from "@/types/platform"

export const deploymentKeys = {
  all: ["deployments"] as const,
  list: (filters?: object) => [...deploymentKeys.all, "list", filters] as const,
  queue: () => [...deploymentKeys.all, "queue"] as const,
  recent: (filters?: object) =>
    [...deploymentKeys.all, "recent", filters] as const,
  detail: (id: string) => [...deploymentKeys.all, "detail", id] as const,
  byService: (serviceId: string) =>
    [...deploymentKeys.all, "byService", serviceId] as const,
  logs: (deploymentId: string) =>
    [...deploymentKeys.all, "logs", deploymentId] as const,
  serviceLogs: (serviceId: string, container?: string) =>
    [...deploymentKeys.all, "serviceLogs", serviceId, container] as const,
}

const isActive = (d: DeploymentRecord) =>
  d.status === DEPLOYMENT_STATUS.PENDING ||
  d.status === DEPLOYMENT_STATUS.BUILDING

export function useServiceDeployments(serviceId: string, enabled = true) {
  return useInfiniteQuery({
    queryKey: deploymentKeys.byService(serviceId),
    queryFn: ({ pageParam }) => getServiceDeployments(serviceId, pageParam),
    initialPageParam: 0,
    getNextPageParam: (lastPage, pages) =>
      lastPage.length === DEPLOYMENT_PAGE_SIZE ? pages.length : undefined,
    // A deployment that starts between two pages moves the last one to the next page as well.
    select: (data) => [
      ...new Map(data.pages.flat().map((d) => [d.id, d])).values(),
    ],
    enabled: Boolean(serviceId) && enabled,
    refetchInterval: (query) =>
      query.state.data?.pages.flat().some(isActive) ? 2000 : false,
  })
}

/**
 * One deployment with its logs. They are read again when its status changes, and while it runs if
 * nothing streams them.
 */
export function useDeployment(deployment: DeploymentRecord, streaming = false) {
  return useQuery({
    queryKey: [...deploymentKeys.detail(deployment.id), deployment.status],
    queryFn: () => getDeployment(deployment.id),
    enabled: Boolean(deployment.id) && !streaming,
    placeholderData: (previous) =>
      previous?.id === deployment.id ? previous : undefined,
    refetchInterval: isActive(deployment) ? 2000 : false,
  })
}

export function useDeploymentLogs(deploymentId: string, enabled = true) {
  return useQuery({
    queryKey: deploymentKeys.logs(deploymentId),
    queryFn: () => getDeploymentLogs(deploymentId),
    enabled: Boolean(deploymentId) && enabled,
  })
}

export function useServiceLogs(
  serviceId: string,
  container?: string,
  tail = 100,
  polling = false
) {
  return useQuery({
    queryKey: deploymentKeys.serviceLogs(serviceId, container),
    queryFn: () => getServiceLogs(serviceId, container, tail),
    enabled: Boolean(serviceId),
    refetchInterval: () => (polling ? 3000 : false),
  })
}

export function useTriggerDeploy(serviceId: string) {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: () => triggerDeploy(serviceId),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: deploymentKeys.byService(serviceId),
      })
      queryClient.invalidateQueries({ queryKey: ["services"] })
    },
  })
}

export function useTriggerRollback(serviceId: string) {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (deploymentId: string) => triggerRollback(deploymentId),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: deploymentKeys.byService(serviceId),
      })
      queryClient.invalidateQueries({ queryKey: ["services"] })
    },
  })
}

export function useDeploymentQueue(enabled = true) {
  return useQuery({
    queryKey: deploymentKeys.queue(),
    queryFn: () => getDeploymentQueue(),
    enabled,
    refetchInterval: (query) => {
      const records = query.state.data
      return Array.isArray(records) && records.length > 0 ? 4000 : 15000
    },
  })
}

export function useRecentDeployments(
  options?: { status?: string; limit?: number },
  enabled = true
) {
  return useQuery({
    queryKey: deploymentKeys.recent(options),
    queryFn: () => getRecentDeployments(options),
    enabled,
  })
}

export function useCancelDeploy(serviceId?: string) {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (deploymentId: string) => cancelDeploy(deploymentId),
    onSuccess: () => {
      if (serviceId) {
        queryClient.invalidateQueries({
          queryKey: deploymentKeys.byService(serviceId),
        })
      }
      queryClient.invalidateQueries({ queryKey: deploymentKeys.all })
      queryClient.invalidateQueries({ queryKey: ["services"] })
    },
  })
}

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
  RECENT_DEPLOYMENTS_PAGE_SIZE,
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
    [...deploymentKeys.all, "recent", ...(filters ? [filters] : [])] as const,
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

/** A deployment that starts between two pages moves the last one to the next page as well. */
const withoutRepeats = (data: { pages: DeploymentRecord[][] }) => [
  ...new Map(data.pages.flat().map((d) => [d.id, d])).values(),
]

export function useServiceDeployments(serviceId: string, enabled = true) {
  return useInfiniteQuery({
    queryKey: deploymentKeys.byService(serviceId),
    queryFn: ({ pageParam }) => getServiceDeployments(serviceId, pageParam),
    initialPageParam: 0,
    getNextPageParam: (lastPage, pages) =>
      lastPage.length === DEPLOYMENT_PAGE_SIZE ? pages.length : undefined,
    select: withoutRepeats,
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

/** The queue and the recent deployments are read again when the server announces a change. */
export function useDeploymentQueue(enabled = true) {
  return useQuery({
    queryKey: deploymentKeys.queue(),
    queryFn: () => getDeploymentQueue(),
    enabled,
  })
}

/** Of all services, newest first. */
export function useRecentDeployments() {
  return useInfiniteQuery({
    queryKey: deploymentKeys.recent(),
    queryFn: ({ pageParam }) =>
      getRecentDeployments({
        limit: RECENT_DEPLOYMENTS_PAGE_SIZE,
        offset: pageParam * RECENT_DEPLOYMENTS_PAGE_SIZE,
      }),
    initialPageParam: 0,
    getNextPageParam: (lastPage, pages) =>
      lastPage.length === RECENT_DEPLOYMENTS_PAGE_SIZE
        ? pages.length
        : undefined,
    select: withoutRepeats,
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

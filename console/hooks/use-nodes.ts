"use client"

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import {
  clearNodeLocation,
  deleteNode,
  generateEnrollToken,
  getNode,
  getNodeMetrics,
  getNodes,
  getDeployLimits,
  getDiskUsage,
  getIngressPorts,
  getNodeReport,
  pruneNodeDisk,
  setDeployLimits,
  type DeployLimits,
  restartNodeAgent,
  setNodeLocation,
  updateNode,
  upgradeNodeTraefik,
} from "@/services/nodes.service"
import type { NodeLocationInput } from "@/services/nodes.service"
import type { NodeRemovalOptions } from "@/lib/node-removal"
import type { ClusterNode } from "@/types/platform"

export const nodeKeys = {
  all: ["nodes"] as const,
  list: (filters?: object) => [...nodeKeys.all, "list", filters] as const,
  detail: (id: string) => [...nodeKeys.all, "detail", id] as const,
  report: (id: string) => [...nodeKeys.all, "report", id] as const,
  ingressPorts: (id: string) => [...nodeKeys.all, "ingress-ports", id] as const,
  deployLimits: (id: string) => [...nodeKeys.all, "deploy-limits", id] as const,
  diskUsage: (id: string) => [...nodeKeys.all, "disk-usage", id] as const,
  metrics: (id: string, range?: string) =>
    [...nodeKeys.all, "metrics", id, range] as const,
}

export function useNodes(filters?: object) {
  return useQuery({
    queryKey: nodeKeys.list(filters),
    queryFn: () => getNodes(),
  })
}

export function useNode(id: string, enabled = true) {
  return useQuery({
    queryKey: nodeKeys.detail(id),
    queryFn: () => getNode(id),
    enabled: Boolean(id) && enabled,
    // Follow a node that is being emptied until nothing is left on it.
    refetchInterval: ({ state: { data } }) =>
      data?.draining && !data.drained ? 5000 : false,
  })
}

export function useNodeMetrics(
  nodeId: string,
  range = "1h",
  nodeMemoryMb = 8192,
  polling = true
) {
  return useQuery({
    queryKey: nodeKeys.metrics(nodeId, range),
    queryFn: () => getNodeMetrics(nodeId, range, nodeMemoryMb),
    enabled: Boolean(nodeId),
    refetchInterval: () => (polling ? 15000 : false),
  })
}

export function useUpdateNode() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: ({
      id,
      updates,
    }: {
      id: string
      updates: Partial<ClusterNode>
    }) => updateNode(id, updates),
    onSuccess: (_, variables) => {
      queryClient.invalidateQueries({ queryKey: nodeKeys.all })
      queryClient.invalidateQueries({
        queryKey: nodeKeys.detail(variables.id),
      })
    },
  })
}

export function useDeleteNode() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: ({
      id,
      options,
    }: {
      id: string
      options?: NodeRemovalOptions
    }) => deleteNode(id, options),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: nodeKeys.all })
    },
  })
}

export function useGenerateEnrollToken() {
  return useMutation({
    mutationFn: (nodeId?: string) => generateEnrollToken(nodeId),
  })
}

export function useRestartNodeAgent() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (id: string) => restartNodeAgent(id),
    onSuccess: (_, id) => {
      queryClient.invalidateQueries({ queryKey: nodeKeys.detail(id) })
    },
  })
}

/** Measured each time it is opened, and never by itself. */
export function useNodeReport(id: string, enabled: boolean) {
  return useQuery({
    queryKey: nodeKeys.report(id),
    queryFn: () => getNodeReport(id),
    enabled,
    staleTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    retry: false,
  })
}

/** Starts a container on the node to look, so it asks once and not on every refresh. */
export function useIngressPorts(id: string, enabled: boolean) {
  return useQuery({
    queryKey: nodeKeys.ingressPorts(id),
    queryFn: () => getIngressPorts(id),
    enabled,
    staleTime: 60_000,
    refetchOnReconnect: false,
    retry: false,
  })
}

/** Docker walks through all volumes for it, so it is measured when a page opens and after a prune. */
export function useDiskUsage(id: string, enabled: boolean) {
  return useQuery({
    queryKey: nodeKeys.diskUsage(id),
    queryFn: () => getDiskUsage(id),
    enabled,
    staleTime: 5 * 60_000,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    retry: false,
  })
}

export function useDeployLimits(id: string, enabled: boolean) {
  return useQuery({
    queryKey: nodeKeys.deployLimits(id),
    queryFn: () => getDeployLimits(id),
    enabled,
  })
}

export function useSetDeployLimits(id: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (limits: DeployLimits) => setDeployLimits(id, limits),
    onSuccess: (saved) =>
      queryClient.setQueryData(nodeKeys.deployLimits(id), saved),
  })
}

export function usePruneNodeDisk() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (id: string) => pruneNodeDisk(id),
    onSuccess: (_, id) => {
      queryClient.invalidateQueries({ queryKey: nodeKeys.diskUsage(id) })
      queryClient.invalidateQueries({ queryKey: nodeKeys.detail(id) })
    },
  })
}

export function useUpgradeNodeTraefik() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (id: string) => upgradeNodeTraefik(id),
    onSuccess: (_, id) => {
      queryClient.invalidateQueries({ queryKey: nodeKeys.detail(id) })
    },
  })
}

export function useSetNodeLocation() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ id, ...location }: NodeLocationInput & { id: string }) =>
      setNodeLocation(id, location),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: nodeKeys.all })
    },
  })
}

export function useClearNodeLocation() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => clearNodeLocation(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: nodeKeys.all })
    },
  })
}

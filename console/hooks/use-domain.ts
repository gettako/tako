"use client"

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import {
  deleteNodeTraefikFile,
  getDomainConfig,
  getNodeTraefikFile,
  getNodeTraefikFiles,
  getNodeTraefikVersion,
  getBehindCloudflare,
  getTraefikAccessLog,
  reloadNodeTraefik,
  saveNodeTraefikFile,
  setBehindCloudflare,
  setTraefikAccessLog,
  updateDomainConfig,
  verifyDomain,
  type TraefikConfigFileFull,
} from "@/services/domain.service"
import type { ClusterDomainConfig } from "@/types/platform"

export const domainKeys = {
  all: ["domain"] as const,
  list: (filters?: object) => [...domainKeys.all, "list", filters] as const,
  detail: (id: string) => [...domainKeys.all, "detail", id] as const,
  config: () => [...domainKeys.all, "config"] as const,
  traefikFiles: (nodeId: string) =>
    [...domainKeys.all, "traefikFiles", nodeId] as const,
  traefikVersion: (nodeId: string) =>
    [...domainKeys.all, "traefikVersion", nodeId] as const,
  traefikFile: (nodeId: string, filename: string) =>
    [...domainKeys.all, "traefikFile", nodeId, filename] as const,
  accessLog: () => [...domainKeys.all, "accessLog"] as const,
  cloudflare: () => [...domainKeys.all, "cloudflare"] as const,
}

export function useDomainConfig() {
  return useQuery({
    queryKey: domainKeys.config(),
    queryFn: () => getDomainConfig(),
  })
}

export function useUpdateDomainConfig() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (config: Partial<ClusterDomainConfig>) =>
      updateDomainConfig(config),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: domainKeys.config() })
    },
  })
}

export function useVerifyDomain() {
  return useMutation({
    mutationFn: ({
      domain,
      expectedIp,
    }: {
      domain: string
      expectedIp?: string
    }) => verifyDomain(domain, expectedIp),
  })
}

export function useNodeTraefikFiles(nodeId: string, enabled = true) {
  return useQuery({
    queryKey: domainKeys.traefikFiles(nodeId),
    queryFn: () => getNodeTraefikFiles(nodeId),
    enabled: Boolean(nodeId) && enabled,
  })
}

export function useNodeTraefikFile(
  nodeId: string,
  fileName: string,
  enabled = true
) {
  return useQuery({
    queryKey: domainKeys.traefikFile(nodeId, fileName),
    queryFn: () => getNodeTraefikFile(nodeId, fileName),
    enabled: Boolean(nodeId && fileName) && enabled,
  })
}

export function useSaveNodeTraefikFile(nodeId: string) {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: ({
      fileName,
      content,
    }: {
      fileName: string
      content: string
    }) => saveNodeTraefikFile(nodeId, fileName, content),
    onSuccess: (_, variables) => {
      queryClient.setQueryData<TraefikConfigFileFull>(
        domainKeys.traefikFile(nodeId, variables.fileName),
        (file) => file && { ...file, content: variables.content }
      )
      queryClient.invalidateQueries({
        queryKey: domainKeys.traefikFiles(nodeId),
      })
      queryClient.invalidateQueries({
        queryKey: domainKeys.traefikFile(nodeId, variables.fileName),
      })
    },
  })
}

export function useDeleteNodeTraefikFile(nodeId: string) {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (fileName: string) => deleteNodeTraefikFile(nodeId, fileName),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: domainKeys.traefikFiles(nodeId),
      })
    },
  })
}

export function useReloadNodeTraefik(nodeId: string) {
  return useMutation({
    mutationFn: () => reloadNodeTraefik(nodeId),
  })
}

export function useTraefikAccessLog() {
  return useQuery({
    queryKey: domainKeys.accessLog(),
    queryFn: () => getTraefikAccessLog(),
  })
}

export function useSetTraefikAccessLog() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (enabled: boolean) => setTraefikAccessLog(enabled),
    onSuccess: (answer) => {
      queryClient.setQueryData(domainKeys.accessLog(), {
        enabled: answer.enabled,
      })
      // traefik.yml changed on the nodes.
      queryClient.invalidateQueries({ queryKey: domainKeys.all })
    },
  })
}

/** Keeps asking while the nodes change, also when the restart cuts off the console itself. */
export function useBehindCloudflare() {
  return useQuery({
    queryKey: domainKeys.cloudflare(),
    queryFn: () => getBehindCloudflare(),
    refetchInterval: (query) => (query.state.data?.applying ? 2000 : false),
  })
}

export function useSetBehindCloudflare() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (enabled: boolean) => setBehindCloudflare(enabled),
    onSuccess: (answer) => {
      queryClient.setQueryData(domainKeys.cloudflare(), answer)
    },
  })
}

export function useNodeTraefikVersion(nodeId: string, enabled = true) {
  return useQuery({
    queryKey: domainKeys.traefikVersion(nodeId),
    queryFn: () => getNodeTraefikVersion(nodeId),
    enabled,
  })
}

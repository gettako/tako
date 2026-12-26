"use client"

import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"

import {
  FUGU_EVENTS_PAGE,
  getFuguEvents,
  getNodeFugu,
  getServiceFugu,
  installNodeFugu,
  removeNodeFugu,
  saveServiceFugu,
  type FuguNode,
  type FuguSettings,
} from "@/services/fugu.service"

const fuguKeys = {
  all: ["fugu"] as const,
  node: (id: string) => [...fuguKeys.all, "node", id] as const,
  service: (id: string) => [...fuguKeys.all, "service", id] as const,
  events: (id: string) => [...fuguKeys.all, "events", id] as const,
}

const pollInterval = (node?: FuguNode) => (node?.applying ? 2_000 : 30_000)

export function useNodeFugu(nodeId: string) {
  return useQuery({
    queryKey: fuguKeys.node(nodeId),
    queryFn: () => getNodeFugu(nodeId),
    refetchInterval: ({ state }) => pollInterval(state.data),
  })
}

export function useChangeNodeFugu(nodeId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (install: boolean) =>
      install ? installNodeFugu(nodeId) : removeNodeFugu(nodeId),
    onSettled: () => queryClient.invalidateQueries({ queryKey: fuguKeys.all }),
  })
}

export function useServiceFugu(serviceId: string, enabled = true) {
  return useQuery({
    queryKey: fuguKeys.service(serviceId),
    queryFn: () => getServiceFugu(serviceId),
    enabled,
    refetchInterval: ({ state }) => pollInterval(state.data?.node),
  })
}

export function useSaveServiceFugu(serviceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (settings: FuguSettings) =>
      saveServiceFugu(serviceId, settings),
    onSuccess: (saved) =>
      queryClient.setQueryData(fuguKeys.service(serviceId), saved),
  })
}

export function useFuguEvents(serviceId: string) {
  return useInfiniteQuery({
    queryKey: fuguKeys.events(serviceId),
    queryFn: ({ pageParam }) => getFuguEvents(serviceId, pageParam),
    initialPageParam: undefined as number | undefined,
    getNextPageParam: (page) =>
      page.length < FUGU_EVENTS_PAGE ? undefined : page.at(-1)?.seq,
    refetchInterval: 10_000,
  })
}

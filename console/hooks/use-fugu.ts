"use client"

import {
  keepPreviousData,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"

import {
  FUGU_EVENTS_PAGE,
  getFugu,
  getFuguEvents,
  getNodeFugu,
  getServiceFugu,
  installNodeFugu,
  removeNodeFugu,
  saveServiceFugu,
  type FuguEventFilters,
  type FuguNode,
  type FuguSettings,
} from "@/services/fugu.service"

const fuguKeys = {
  all: ["fugu"] as const,
  node: (id: string) => [...fuguKeys.all, "node", id] as const,
  service: (id: string) => [...fuguKeys.all, "service", id] as const,
  events: (filters: FuguEventFilters) =>
    [...fuguKeys.all, "events", filters] as const,
}

const pollInterval = (node?: FuguNode) => (node?.applying ? 2_000 : 30_000)

/** False until the server says otherwise. */
export function useFuguInUse(): boolean {
  const { data } = useQuery({
    queryKey: [...fuguKeys.all, "inUse"],
    queryFn: getFugu,
    staleTime: 60_000,
  })
  return data?.inUse ?? false
}

export function useNodeFugu(nodeId: string) {
  return useQuery({
    queryKey: fuguKeys.node(nodeId),
    queryFn: () => getNodeFugu(nodeId),
    refetchInterval: ({ state }) => pollInterval(state.data),
  })
}

export type FuguChange = "install" | "remove" | "purge"

export function useChangeNodeFugu(nodeId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (change: FuguChange) =>
      change === "install"
        ? installNodeFugu(nodeId)
        : removeNodeFugu(nodeId, change === "purge"),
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

export function useFuguEvents(filters: FuguEventFilters) {
  return useInfiniteQuery({
    queryKey: fuguKeys.events(filters),
    queryFn: ({ pageParam }) => getFuguEvents(filters, pageParam),
    initialPageParam: undefined as number | undefined,
    getNextPageParam: (page) =>
      page.length < FUGU_EVENTS_PAGE ? undefined : page.at(-1)?.seq,
    placeholderData: keepPreviousData,
    refetchInterval: 10_000,
  })
}

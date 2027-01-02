"use client"

import * as React from "react"
import {
  infiniteQueryOptions,
  keepPreviousData,
  queryOptions,
  useInfiniteQuery,
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
  type QueryClient,
} from "@tanstack/react-query"

import { fuguSettings, withoutRules } from "@/lib/fugu"
import {
  FUGU_EVENTS_PAGE,
  forgetFuguAddress,
  getFugu,
  getFuguAddress,
  getFuguCountries,
  deleteFuguRule,
  getFuguEvents,
  getFuguHours,
  getFuguImpact,
  getFuguReputation,
  getFuguRules,
  getFuguServices,
  getFuguSharing,
  getFuguSources,
  getNodeFugu,
  getNodeFuguUsage,
  getServiceFugu,
  installNodeFugu,
  liftFuguBan,
  liftSharedFuguBan,
  orderFuguRules,
  saveFuguRule,
  saveFuguSharing,
  type FuguOwnRule,
  removeNodeFugu,
  saveServiceFugu,
  setCtiKey,
  setFuguEventDays,
  setFuguStrictTrial,
  testServiceFugu,
  updateNodeFugu,
  type FuguEventFilters,
  type FuguMode,
  type FuguNode,
  type FuguSettings,
  type SkippedRule,
} from "@/services/fugu.service"
import type { ClusterNode } from "@/types/platform"

const fuguKeys = {
  all: ["fugu"] as const,
  overview: () => [...fuguKeys.all, "inUse"] as const,
  node: (id: string) => [...fuguKeys.all, "node", id] as const,
  rules: () => [...fuguKeys.all, "rules"] as const,
  sharing: () => [...fuguKeys.all, "sharing"] as const,
  services: () => [...fuguKeys.all, "services"] as const,
  service: (id: string) => [...fuguKeys.all, "service", id] as const,
  impact: (id: string) => [...fuguKeys.all, "impact", id] as const,
  events: (filters: FuguEventFilters) =>
    [...fuguKeys.all, "events", filters] as const,
  hours: (filters: FuguEventFilters, days: number) =>
    [...fuguKeys.all, "hours", filters, days] as const,
  countries: (filters: FuguEventFilters, days: number) =>
    [...fuguKeys.all, "countries", filters, days] as const,
}

/** The server says when requests were caught, but the period of a chart also moves without any. */
const PERIOD_MOVES = 5 * 60_000

/** Reads the caught requests again. The repeats in an open Inspect stand still while someone reads. */
export function refreshCaughtRequests(queryClient: QueryClient) {
  void queryClient.invalidateQueries({
    queryKey: fuguKeys.all,
    predicate: ({ queryKey: [, kind, filters] }) =>
      kind === "hours" ||
      kind === "countries" ||
      (kind === "events" && (filters as FuguEventFilters).grouped === true),
    // A tab in the background reads them when it is looked at again.
    refetchType: document.visibilityState === "hidden" ? "none" : "active",
  })
}

/** Fast while something is about to change: also until a Fugu that just started has its first figures. */
const pollInterval = (node?: FuguNode) => {
  if (node?.applying || node?.update?.checking || node?.update?.updating) {
    return 2_000
  }
  return node?.installed && !node.error && !node.usage.fugu ? 5_000 : 30_000
}

export function useFugu() {
  return useQuery({
    queryKey: fuguKeys.overview(),
    queryFn: getFugu,
    staleTime: 60_000,
  })
}

/** False until the server says otherwise. */
export const useFuguInUse = (): boolean => useFugu().data?.inUse ?? false

export function useSetFuguEventDays() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: setFuguEventDays,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: fuguKeys.all }),
  })
}

export function useSetCtiKey() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: setCtiKey,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: fuguKeys.all }),
  })
}

export function useFuguAddress(address: string) {
  return useQuery({
    queryKey: [...fuguKeys.all, "address", address],
    queryFn: () => getFuguAddress(address),
  })
}

/** Asked once, as each lookup counts. */
export function useFuguReputation(address: string) {
  return useQuery({
    queryKey: [...fuguKeys.all, "reputation", address],
    queryFn: () => getFuguReputation(address),
    staleTime: Infinity,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
}

export function useForgetFuguAddress() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: forgetFuguAddress,
    onSettled: () => queryClient.invalidateQueries({ queryKey: fuguKeys.all }),
  })
}

const nodeFugu = (nodeId: string) =>
  queryOptions({
    queryKey: fuguKeys.node(nodeId),
    queryFn: () => getNodeFugu(nodeId),
    refetchInterval: ({ state }) => pollInterval(state.data),
  })

export const useNodeFugu = (nodeId: string) => useQuery(nodeFugu(nodeId))

/** Those of the nodes that run an older Fugu than the registry has. */
export function useNodesWithOldFugu(nodes: ClusterNode[]) {
  const states = useQueries({ queries: nodes.map(({ id }) => nodeFugu(id)) })
  return nodes.filter((_, i) => states[i].data?.update?.available)
}

export function useNodeFuguUsage(nodeId: string) {
  return useQuery({
    queryKey: [...fuguKeys.node(nodeId), "usage"],
    queryFn: () => getNodeFuguUsage(nodeId),
    refetchInterval: 60_000,
  })
}

export function useUpdateNodeFugu(nodeId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: () => updateNodeFugu(nodeId),
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: fuguKeys.node(nodeId) }),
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
    refetchInterval: ({ state }) =>
      // A new ban should show about when its event does.
      Math.min(
        pollInterval(state.data?.node),
        state.data?.ban ? 10_000 : Infinity
      ),
  })
}

export function useSaveServiceFugu(serviceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (settings: FuguSettings) =>
      saveServiceFugu(serviceId, settings),
    onSuccess: (saved) => {
      queryClient.setQueryData(fuguKeys.service(serviceId), saved)
      // The mode decides whether a rule denies.
      void queryClient.invalidateQueries({ queryKey: fuguKeys.services() })
      return queryClient.invalidateQueries({ queryKey: fuguKeys.rules() })
    },
  })
}

export function useFuguImpact(serviceId: string) {
  return useQuery({
    queryKey: fuguKeys.impact(serviceId),
    queryFn: () => getFuguImpact(serviceId),
    refetchInterval: 30_000,
  })
}

/** Starts or stops a week in which Strict only takes notes. */
export function useFuguStrictTrial(serviceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (on: boolean) => setFuguStrictTrial(serviceId, on),
    onSuccess: (impact) => {
      queryClient.setQueryData(fuguKeys.impact(serviceId), impact)
      // The node begins to change.
      return queryClient.invalidateQueries({
        queryKey: fuguKeys.service(serviceId),
      })
    },
  })
}

export function useFuguServices() {
  return useQuery({
    queryKey: fuguKeys.services(),
    queryFn: getFuguServices,
    refetchInterval: 30_000,
  })
}

/**
 * Leaves the other settings of the services as they are. One that fails does not stop the rest, so
 * the answer lists those that did not change.
 */
export function useSetFuguModes() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: async ({
      serviceIds,
      mode,
    }: {
      serviceIds: string[]
      mode: FuguMode
    }) => {
      const failed: { serviceId: string; error: unknown }[] = []
      for (const serviceId of serviceIds) {
        try {
          const now = fuguSettings(await getServiceFugu(serviceId))
          const saved = await saveServiceFugu(serviceId, { ...now, mode })
          queryClient.setQueryData(fuguKeys.service(serviceId), saved)
        } catch (error) {
          failed.push({ serviceId, error })
        }
      }
      return failed
    },
    onSettled: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: fuguKeys.services() }),
        queryClient.invalidateQueries({ queryKey: fuguKeys.rules() }),
      ]),
  })
}

/** The addresses behind the requests that are still kept of a period in UTC. */
export function useFuguSources(
  { first, end }: { first: string; end: string },
  project: string
) {
  const [from, until] = [first, end].map((day) => new Date(day).toISOString())
  return useQuery({
    queryKey: [...fuguKeys.all, "sources", from, until, project],
    queryFn: () => getFuguSources(from, until, project),
  })
}

export function useFuguRules() {
  return useQuery({
    queryKey: fuguKeys.rules(),
    queryFn: getFuguRules,
    refetchInterval: 30_000,
  })
}

/** Every change answers with all rules. */
function useRuleChange<V>(change: (v: V) => Promise<FuguOwnRule[]>) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: change,
    onSuccess: (rules) => queryClient.setQueryData(fuguKeys.rules(), rules),
    // Someone else may have changed them.
    onError: () =>
      queryClient.invalidateQueries({ queryKey: fuguKeys.rules() }),
  })
}

export const useSaveFuguRule = () => useRuleChange(saveFuguRule)
export const useOrderFuguRules = () => useRuleChange(orderFuguRules)
export const useDeleteFuguRule = () => useRuleChange(deleteFuguRule)

export const useTestServiceFugu = (serviceId: string) =>
  useMutation({ mutationFn: () => testServiceFugu(serviceId) })

export function useLiftFuguBan(serviceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (banId: string) => liftFuguBan(serviceId, banId),
    // It can be over already, and a shared one ends on other services too.
    onSettled: () => queryClient.invalidateQueries({ queryKey: fuguKeys.all }),
  })
}

export function useFuguSharing(enabled = true) {
  return useQuery({
    queryKey: fuguKeys.sharing(),
    queryFn: getFuguSharing,
    enabled,
    refetchInterval: 30_000,
  })
}

export function useSaveFuguSharing() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: saveFuguSharing,
    onSuccess: (saved) => queryClient.setQueryData(fuguKeys.sharing(), saved),
  })
}

export function useLiftSharedFuguBan() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: liftSharedFuguBan,
    onSettled: () => queryClient.invalidateQueries({ queryKey: fuguKeys.all }),
  })
}

/** Switches rules off for a path of each service, and leaves its other settings as they are. */
export function useSkipRules() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: async (skip: {
      serviceIds: string[]
      path: string
      rules: SkippedRule[]
    }) => {
      for (const id of skip.serviceIds) {
        const now = await getServiceFugu(id)
        const next = withoutRules(now, skip.path, skip.rules)
        if (next) {
          queryClient.setQueryData(
            fuguKeys.service(id),
            await saveServiceFugu(id, next)
          )
        }
      }
    },
  })
}

const eventPages = (filters: FuguEventFilters) =>
  infiniteQueryOptions({
    queryKey: fuguKeys.events(filters),
    queryFn: ({ pageParam }) => getFuguEvents(filters, pageParam),
    initialPageParam: undefined as number | undefined,
    getNextPageParam: (page) =>
      page.length < FUGU_EVENTS_PAGE ? undefined : page.at(-1)?.seq,
  })

/** Attacks, each with its repeats as one, a page at a time. Other filters start at the first page. */
export function useFuguEvents(filters: FuguEventFilters) {
  const chosen = JSON.stringify(filters)
  const [place, setPlace] = React.useState({ chosen, cursors: [] as number[] })
  const cursors = place.chosen === chosen ? place.cursors : []
  const before = cursors.at(-1)
  const query = useQuery({
    queryKey: [...fuguKeys.events({ ...filters, grouped: true }), before],
    queryFn: () => getFuguEvents({ ...filters, grouped: true }, before),
    placeholderData: keepPreviousData,
  })
  const last = query.data?.at(-1)?.seq
  const isFull = query.data?.length === FUGU_EVENTS_PAGE
  return {
    query,
    pages: {
      page: cursors.length + 1,
      isLoading: query.isPlaceholderData,
      onNewer:
        cursors.length > 0
          ? () => setPlace({ chosen, cursors: cursors.slice(0, -1) })
          : undefined,
      onOlder:
        isFull && last !== undefined
          ? () => setPlace({ chosen, cursors: [...cursors, last] })
          : undefined,
    },
  }
}

export type FuguPages = ReturnType<typeof useFuguEvents>["pages"]

/** The repeats of an attack. They stand still while someone reads them. */
export function useFuguRepeats(filters: FuguEventFilters, enabled: boolean) {
  return useInfiniteQuery({
    ...eventPages(filters),
    enabled,
    refetchOnWindowFocus: false,
  })
}

export function useFuguHours(filters: FuguEventFilters, days: number) {
  return useQuery({
    queryKey: fuguKeys.hours(filters, days),
    queryFn: () => getFuguHours(filters, days),
    placeholderData: keepPreviousData,
    refetchInterval: PERIOD_MOVES,
  })
}

export function useFuguCountries(filters: FuguEventFilters, days: number) {
  return useQuery({
    queryKey: fuguKeys.countries(filters, days),
    queryFn: () => getFuguCountries(filters, days),
    placeholderData: keepPreviousData,
    refetchInterval: PERIOD_MOVES,
  })
}

/** How often to ask for an event that the node has not reported yet. */
const EVENT_TRIES = 10

/** One event. A new one is there only after the next heartbeat of its node. */
export function useFuguEvent(id: string) {
  const queryClient = useQueryClient()
  const queryKey = fuguKeys.events({ id })
  const { data, isError } = useQuery({
    queryKey,
    queryFn: () => getFuguEvents({ id }),
    refetchInterval: (query) =>
      query.state.data?.length === 0 &&
      query.state.dataUpdateCount < EVENT_TRIES
        ? 1000
        : false,
  })
  const tries = queryClient.getQueryState(queryKey)?.dataUpdateCount ?? 0
  return {
    data: data?.[0],
    isError,
    isMissing: data?.length === 0 && tries >= EVENT_TRIES,
  }
}

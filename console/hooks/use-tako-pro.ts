"use client"

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import {
  activateTakoPro,
  checkTakoPro,
  deleteStatusPage,
  dismissFuguFinding,
  getTakoPro,
  getFuguReport,
  getFuguReports,
  getFuguReview,
  getStatusPages,
  pasteLicenceList,
  removeTakoPro,
  saveMailServer,
  saveStatusPage,
  saveTakoProSettings,
  testMailServer,
} from "@/services/tako-pro.service"

const proKeys = {
  all: ["tako-pro"] as const,
  state: ["tako-pro", "state"] as const,
  review: ["tako-pro", "review"] as const,
}

export function useTakoPro() {
  return useQuery({
    queryKey: proKeys.state,
    queryFn: getTakoPro,
    refetchInterval: ({ state: { data } }) =>
      data?.applying || (data?.installed && !data.status && !data.error)
        ? 2_000
        : 30_000,
  })
}

/** Every change can end or begin Pro, so everything is asked again. */
function useProChange<T>(mutationFn: (value: T) => Promise<unknown>) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn,
    onSettled: () => queryClient.invalidateQueries({ queryKey: proKeys.all }),
  })
}

export const useActivateTakoPro = () => useProChange(activateTakoPro)
export const useRemoveTakoPro = () => useProChange(removeTakoPro)
export const useSaveTakoProSettings = () => useProChange(saveTakoProSettings)
export const useCheckTakoPro = () => useProChange<void>(checkTakoPro)
export const usePasteLicenceList = () => useProChange(pasteLicenceList)
export const useDismissFuguFinding = () => useProChange(dismissFuguFinding)

export const useSaveStatusPage = () => useProChange(saveStatusPage)
export const useDeleteStatusPage = () => useProChange(deleteStatusPage)
export const useSaveMailServer = () => useProChange(saveMailServer)
export const useTestMailServer = () => useProChange(testMailServer)

export function useStatusPages() {
  return useQuery({
    queryKey: [...proKeys.all, "pages"],
    queryFn: getStatusPages,
  })
}

export function useFuguReview() {
  return useQuery({
    queryKey: proKeys.review,
    queryFn: getFuguReview,
    refetchInterval: 60_000,
  })
}

export function useFuguReports() {
  return useQuery({
    queryKey: [...proKeys.all, "reports"],
    queryFn: getFuguReports,
  })
}

export function useFuguReport(period: string | undefined, project: string) {
  return useQuery({
    queryKey: [...proKeys.all, "report", period, project],
    queryFn: () => getFuguReport(period!, project),
    enabled: Boolean(period),
  })
}

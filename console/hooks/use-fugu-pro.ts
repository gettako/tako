"use client"

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import {
  dismissFuguFinding,
  getFuguPro,
  getFuguReport,
  getFuguReports,
  getFuguReview,
  installFuguPro,
  removeFuguPro,
  saveFuguLicence,
  saveFuguProSettings,
  updateFuguLicenceList,
} from "@/services/fugu-pro.service"

const proKeys = {
  all: ["fugu-pro"] as const,
  state: ["fugu-pro", "state"] as const,
  review: ["fugu-pro", "review"] as const,
}

export function useFuguPro() {
  return useQuery({
    queryKey: proKeys.state,
    queryFn: getFuguPro,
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

export const useInstallFuguPro = () => useProChange<void>(installFuguPro)
export const useRemoveFuguPro = () => useProChange(removeFuguPro)
export const useSaveFuguLicence = () => useProChange(saveFuguLicence)
export const useSaveFuguProSettings = () => useProChange(saveFuguProSettings)
export const useUpdateFuguLicenceList = () =>
  useProChange((list: string) => updateFuguLicenceList(list))
export const useDismissFuguFinding = () => useProChange(dismissFuguFinding)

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

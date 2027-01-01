"use client"

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import { usePlatformData } from "@/context/platform-data-context"
import { useFugu } from "@/hooks/use-fugu"
import { isAdminRole } from "@/lib/roles"
import { canOpenFeature, mainBrand, type TakoProFeature } from "@/lib/tako-pro"
import {
  activateTakoPro,
  checkTakoPro,
  deleteAnnouncement,
  deleteStatusPage,
  dismissFuguFinding,
  getTakoPro,
  getFuguReport,
  getFuguReports,
  getFuguReview,
  getFuguYear,
  getReportMailings,
  getStatusPages,
  pasteLicenseList,
  postAnnouncement,
  removeTakoPro,
  saveReportMailings,
  saveStatusPage,
  saveTakoProSettings,
  updateAnnouncement,
  updateTakoPro,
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
      data?.applying ||
      data?.update?.checking ||
      data?.update?.updating ||
      (data?.installed && !data.status && !data.error)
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
export const useUpdateTakoPro = () => useProChange<void>(updateTakoPro)
export const useRemoveTakoPro = () => useProChange(removeTakoPro)
export const useSaveTakoProSettings = () => useProChange(saveTakoProSettings)
export const useCheckTakoPro = () => useProChange<void>(checkTakoPro)
export const usePasteLicenseList = () => useProChange(pasteLicenseList)
export const useDismissFuguFinding = () => useProChange(dismissFuguFinding)

export const useSaveStatusPage = () => useProChange(saveStatusPage)
export const useDeleteStatusPage = () => useProChange(deleteStatusPage)
export const usePostAnnouncement = () => useProChange(postAnnouncement)
export const useUpdateAnnouncement = () => useProChange(updateAnnouncement)
export const useDeleteAnnouncement = () => useProChange(deleteAnnouncement)

/** Every page asks this, so it does not poll like the settings. */
const useQuietTakoPro = (enabled: boolean) =>
  useQuery({
    queryKey: proKeys.state,
    queryFn: getTakoPro,
    staleTime: 60_000,
    enabled,
  })

export const useMainBrand = () => mainBrand(useQuietTakoPro(true).data?.status)

/** False until the server says otherwise. What is there stays in reach after the end of a license. */
function useCanOpen(feature: TakoProFeature, enabled: boolean): boolean {
  const { data } = useQuietTakoPro(enabled)
  return (
    enabled && Boolean(data?.installed) && canOpenFeature(data?.status, feature)
  )
}

export const useHasStatusPages = () =>
  useCanOpen("status-pages", isAdminRole(usePlatformData().currentUser.role))

/** Whether reports have a place of their own. With Fugu they are a tab of its page. */
export const useHasReportsPage = () =>
  useCanOpen("report-year", useFugu().data?.inUse === false)

export function useStatusPages(enabled: boolean) {
  return useQuery({
    enabled,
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

/** Fails with a Tako Pro older than this console. */
export function useReportMailings(enabled: boolean) {
  return useQuery({
    enabled,
    queryKey: [...proKeys.all, "mailings"],
    queryFn: getReportMailings,
    retry: false,
  })
}

export const useSaveReportMailings = () => useProChange(saveReportMailings)

export function useFuguYear(enabled: boolean, project: string) {
  return useQuery({
    enabled,
    queryKey: [...proKeys.all, "year", project],
    queryFn: () => getFuguYear(project),
  })
}

export function useFuguReport(period: string | undefined, project: string) {
  return useQuery({
    queryKey: [...proKeys.all, "report", period, project],
    queryFn: () => getFuguReport(period!, project),
    enabled: Boolean(period),
  })
}

"use client"

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import {
  getMailServer,
  saveMailServer,
  testNotifications,
} from "@/services/settings.service"

const queryKey = ["mail-server"] as const

export function useMailServer(enabled: boolean) {
  return useQuery({ queryKey, queryFn: getMailServer, enabled })
}

export function useSaveMailServer() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: saveMailServer,
    onSuccess: (mail) => queryClient.setQueryData(queryKey, mail),
  })
}

export function useTestMailServer() {
  return useMutation({
    mutationFn: async (to: string) => {
      const { ok, error } = await testNotifications({ emailRecipients: to })
      if (!ok) throw new Error(error)
    },
  })
}

"use client"

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import {
  getRateLimit,
  saveRateLimit,
  type RateLimit,
} from "@/services/rate-limit.service"

const key = (serviceId: string) => ["rate-limit", serviceId] as const

export function useRateLimit(serviceId: string) {
  return useQuery({
    queryKey: key(serviceId),
    queryFn: () => getRateLimit(serviceId),
  })
}

export function useSaveRateLimit(serviceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (limit: RateLimit) => saveRateLimit(serviceId, limit),
    onSuccess: (saved) => queryClient.setQueryData(key(serviceId), saved),
  })
}

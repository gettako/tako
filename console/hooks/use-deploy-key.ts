"use client"

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import { createDeployKey, getDeployKey } from "@/services/deploy-key.service"

const key = (serviceId: string) => ["deploy-key", serviceId] as const

export function useDeployKey(serviceId: string) {
  return useQuery({
    queryKey: key(serviceId),
    queryFn: () => getDeployKey(serviceId),
  })
}

export function useCreateDeployKey(serviceId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: () => createDeployKey(serviceId),
    onSuccess: (created) => queryClient.setQueryData(key(serviceId), created),
  })
}

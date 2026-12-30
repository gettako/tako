"use client"

import { keepPreviousData, useQuery } from "@tanstack/react-query"
import { getClusterMetrics } from "@/services/monitoring.service"

export const monitoringKeys = {
  all: ["monitoring"] as const,
  clusterMetrics: (range?: string) =>
    [...monitoringKeys.all, "clusterMetrics", range] as const,
}

export function useClusterMetrics(range = "1h", polling = true) {
  return useQuery({
    queryKey: monitoringKeys.clusterMetrics(range),
    queryFn: () => getClusterMetrics(range),
    refetchInterval: () => (polling ? 15000 : false),
    placeholderData: keepPreviousData,
  })
}

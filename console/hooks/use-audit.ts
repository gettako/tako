"use client"

import { useQuery } from "@tanstack/react-query"
import { getAuditLogs } from "@/services/audit.service"

export const auditKeys = {
  all: ["audit"] as const,
  list: (filters?: object) => [...auditKeys.all, "list", filters] as const,
  detail: (id: string) => [...auditKeys.all, "detail", id] as const,
}

export function useAuditLogs(limit = 200) {
  return useQuery({
    queryKey: auditKeys.list({ limit }),
    queryFn: () => getAuditLogs(limit),
  })
}

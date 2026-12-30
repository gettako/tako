"use client"

import { keepPreviousData, useQuery } from "@tanstack/react-query"
import { readPage } from "@/hooks/use-pages"
import { getAuditLogs, type AuditLogFilters } from "@/services/audit.service"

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

/** One page, filtered by the server, newest first. */
export function useAuditLogPage(filters: AuditLogFilters, page: number) {
  return useQuery({
    queryKey: auditKeys.list({ page, ...filters }),
    queryFn: () =>
      readPage(page, (limit, offset) => getAuditLogs(limit, filters, offset)),
    placeholderData: keepPreviousData,
  })
}

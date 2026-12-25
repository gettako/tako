"use client"

import {
  keepPreviousData,
  useInfiniteQuery,
  useQuery,
} from "@tanstack/react-query"
import {
  AUDIT_PAGE_SIZE,
  getAuditLogs,
  joinAuditPages,
  type AuditLogFilters,
} from "@/services/audit.service"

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

/** Filtered by the server, newest first, one page at a time. */
export function useAuditLogPages(filters: AuditLogFilters) {
  return useInfiniteQuery({
    queryKey: auditKeys.list({ pages: true, ...filters }),
    queryFn: ({ pageParam }) =>
      getAuditLogs(AUDIT_PAGE_SIZE, filters, pageParam * AUDIT_PAGE_SIZE),
    initialPageParam: 0,
    getNextPageParam: (lastPage, pages) =>
      lastPage.length === AUDIT_PAGE_SIZE ? pages.length : undefined,
    select: (data) => joinAuditPages(data.pages),
    placeholderData: keepPreviousData,
  })
}

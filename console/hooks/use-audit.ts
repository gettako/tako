"use client"

import {
  keepPreviousData,
  useInfiniteQuery,
  useQuery,
} from "@tanstack/react-query"
import { readPage } from "@/hooks/use-pages"
import {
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

/** One page, filtered by the server, newest first. */
export function useAuditLogPage(filters: AuditLogFilters, page: number) {
  return useQuery({
    queryKey: auditKeys.list({ page, ...filters }),
    queryFn: () =>
      readPage(page, (limit, offset) => getAuditLogs(limit, filters, offset)),
    placeholderData: keepPreviousData,
  })
}

const ACTIVITY_PAGE_SIZE = 20

/** What one user did, newest first. It grows by a page at a time. */
export function useUserActivity(actorId: string) {
  return useInfiniteQuery({
    queryKey: auditKeys.list({ activity: actorId }),
    queryFn: ({ pageParam }) =>
      getAuditLogs(
        ACTIVITY_PAGE_SIZE,
        { actorId },
        pageParam * ACTIVITY_PAGE_SIZE
      ),
    initialPageParam: 0,
    getNextPageParam: (lastPage, pages) =>
      lastPage.length === ACTIVITY_PAGE_SIZE ? pages.length : undefined,
    select: (data) => joinAuditPages(data.pages),
  })
}

import { apiGet, type ApiAuditLog } from "@/lib/api"
import { adaptAuditLog } from "@/lib/adapters"
import type { AuditLogEntry } from "@/types/platform"

/** The most entries the server returns at once. */
export const AUDIT_PAGE_SIZE = 200

export interface AuditLogFilters {
  search?: string
  category?: string
  actorType?: string
  /** Only what this user did. */
  actorId?: string
  status?: string
}

export async function getAuditLogs(
  limit = AUDIT_PAGE_SIZE,
  filters: AuditLogFilters = {},
  offset = 0
): Promise<AuditLogEntry[]> {
  const params = new URLSearchParams({ limit: String(limit) })
  if (offset) params.set("offset", String(offset))
  for (const [name, value] of Object.entries(filters)) {
    if (value) params.set(name, value)
  }
  const data = await apiGet<ApiAuditLog[]>(`/audit-logs?${params}`)
  return data.map(adaptAuditLog)
}

/** Entries that arrive between two pages move the last ones to the next page as well. */
export function joinAuditPages(pages: AuditLogEntry[][]): AuditLogEntry[] {
  return [...new Map(pages.flat().map((entry) => [entry.id, entry])).values()]
}

/** Every entry that matches, however many pages it takes. */
export async function getAllAuditLogs(
  filters: AuditLogFilters
): Promise<AuditLogEntry[]> {
  const pages: AuditLogEntry[][] = []
  do {
    pages.push(
      await getAuditLogs(
        AUDIT_PAGE_SIZE,
        filters,
        pages.length * AUDIT_PAGE_SIZE
      )
    )
  } while (pages[pages.length - 1].length === AUDIT_PAGE_SIZE)
  return joinAuditPages(pages)
}

export function auditLogsToCsv(entries: AuditLogEntry[]): string {
  const quote = (value: string) => `"${value.replace(/"/g, '""')}"`
  return [
    "id,timestamp,category,action,actor_name,actor_type,target,status,details",
    ...entries.map((e) =>
      [
        e.id,
        e.timestamp,
        e.category,
        e.action,
        e.actor.name,
        e.actor.type,
        e.target,
        e.status,
        e.details,
      ]
        .map(quote)
        .join(",")
    ),
  ].join("\n")
}

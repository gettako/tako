import { apiGet, type ApiAuditLog } from "@/lib/api"
import { adaptAuditLog } from "@/lib/adapters"
import type { AuditLogEntry } from "@/types/platform"

export async function getAuditLogs(limit = 200): Promise<AuditLogEntry[]> {
  const data = await apiGet<ApiAuditLog[]>(`/audit-logs?limit=${limit}`)
  return data.map(adaptAuditLog)
}

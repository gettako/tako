import { Metadata } from "next"

import { AuditLogsView } from "@/components/audit/audit-logs-view"

export const metadata: Metadata = {
  title: "Audit Logs",
  description:
    "Deployments, agent connections and security changes.",
}

export default function AuditLogsPage() {
  return <AuditLogsView />
}

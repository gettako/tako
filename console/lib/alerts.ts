import type { Route } from "next"

import type { ApiAlertRule, ApiFiringAlert } from "@/lib/api"

export const ALERT_NAMES: Record<ApiFiringAlert["rule"], string> = {
  node_disk: "Node disk is full",
  node_memory: "Node memory is full",
  node_offline: "Node is offline",
  service_down: "Service is down",
  service_oom: "Service ran out of memory",
  cron_failed: "Cron job failed",
  fugu_down: "Fugu does not protect",
  domain_dns: "Domain points elsewhere",
  backup_failed: "Backup failed",
  backup_overdue: "Backup is overdue",
  certificate: "Certificate is not renewed",
} satisfies Record<ApiAlertRule["id"] | "certificate", string>

/** Where the problem can be looked at and fixed. */
export function alertHref(alert: ApiFiringAlert): Route {
  if (alert.nodeId) {
    const tab = alert.rule === "fugu_down" ? "?tab=fugu" : ""
    return `/nodes/${alert.nodeId}${tab}` as Route
  }
  if (alert.serviceId && alert.projectId) {
    let tab = ""
    if (alert.rule === "domain_dns" || alert.rule === "certificate") {
      tab = "?tab=settings&section=domains"
    } else if (alert.rule === "cron_failed") {
      tab = "?tab=crons"
    } else if (alert.database) {
      tab = "?tab=settings&section=backups"
    } else if (alert.rule.startsWith("backup_")) {
      tab = "?tab=volume-backups"
    }
    return `/projects/${alert.projectId}/services/${alert.serviceId}${tab}` as Route
  }
  return "/settings?tab=backups"
}

import { expect, test } from "bun:test"

import { alertHref } from "@/lib/alerts"

test("an alert leads to the place where it can be fixed", () => {
  const service = { name: "x", serviceId: "s", projectId: "p" }
  const at = "/projects/p/services/s"
  expect(
    [
      alertHref({ rule: "node_disk", name: "x", nodeId: "n" }),
      alertHref({ rule: "fugu_down", name: "x", nodeId: "n" }),
      alertHref({ rule: "service_down", ...service }),
      alertHref({ rule: "service_oom", ...service }),
      alertHref({ rule: "cron_failed", ...service }),
      alertHref({ rule: "domain_dns", ...service }),
      alertHref({ rule: "backup_failed", ...service }),
      alertHref({ rule: "backup_failed", ...service, database: true }),
      alertHref({ rule: "backup_overdue", name: "Cluster snapshot" }),
    ].map(String)
  ).toEqual([
    "/nodes/n",
    "/nodes/n?tab=fugu",
    at,
    at,
    `${at}?tab=crons`,
    `${at}?tab=settings&section=domains`,
    `${at}?tab=volume-backups`,
    `${at}?tab=settings&section=backups`,
    "/settings?tab=backups",
  ])
})

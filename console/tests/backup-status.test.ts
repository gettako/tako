import { describe, expect, test } from "bun:test"

import { hasBackupProblem, sortBackups } from "@/lib/backup-status"

const service = (serviceName: string, state: "ok" | "stale") => ({
  serviceId: serviceName,
  serviceName,
  projectId: "p",
  scheduled: true,
  state,
})

describe("backup status", () => {
  test("no schedule is not a problem by itself, one overdue service is", () => {
    const snapshot = { state: "none", scheduled: false } as const
    expect(hasBackupProblem(undefined)).toBe(false)
    expect(hasBackupProblem({ snapshot, services: [service("a", "ok")] })).toBe(
      false
    )
    expect(
      hasBackupProblem({ snapshot, services: [service("a", "stale")] })
    ).toBe(true)
  })

  test("lists problems first, then by name", () => {
    const names = sortBackups([
      service("b", "ok"),
      service("a", "ok"),
      service("c", "stale"),
    ]).map((s) => s.serviceName)
    expect(names).toEqual(["c", "a", "b"])
  })
})

import { describe, expect, it } from "bun:test"

import { adaptAuditLog } from "../lib/adapters"

const entry = (id: string, name: string, email = "") =>
  adaptAuditLog({
    id: "aud-1",
    actor: { id, name, email },
    action: "deploy_service",
    targetType: "service",
    targetId: "srv-1",
    targetName: "web",
    ipAddress: "",
    timestamp: "2026-01-01T00:00:00Z",
  })

// #310
describe("adaptAuditLog actor", () => {
  it("keeps the id and email of the acting user", () => {
    expect(entry("usr-1", "Sam", "sam@example.com").actor).toEqual({
      id: "usr-1",
      name: "Sam",
      email: "sam@example.com",
      type: "user",
    })
  })

  it("does not show Tako, GitHub, the CLI or an unknown visitor as a user", () => {
    for (const id of ["system", "github", "cli", "anonymous", ""]) {
      expect(entry(id, "Some name").actor.type).toBe("system")
    }
  })

  it("shows a user whose name contains agent as a user", () => {
    expect(entry("usr-2", "Agent Smith").actor.type).toBe("user")
  })
})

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

// #334
describe("adaptAuditLog category, status and details", () => {
  const log = {
    id: "aud-2",
    actor: { id: "usr-1", name: "Sam", email: "" },
    action: "2FA Disabled",
    targetType: "security",
    targetId: "",
    targetName: "2FA",
    ipAddress: "",
    timestamp: "2026-01-01T00:00:00Z",
  }

  it("takes the category and status from the server", () => {
    const entry = adaptAuditLog({
      ...log,
      category: "security",
      status: "failure",
    })
    expect(entry.category).toBe("security")
    expect(entry.status).toBe("failure")
  })

  it("does not call an entry failed because of its name", () => {
    const entry = adaptAuditLog({
      ...log,
      action: "clear_failed_jobs",
      category: "config",
      status: "success",
    })
    expect(entry.status).toBe("success")
  })

  it("still reads entries of a server that sends neither", () => {
    const entry = adaptAuditLog({ ...log, targetType: "node", action: "drain" })
    expect(entry.category).toBe("node")
    expect(entry.status).toBe("success")
  })

  it("shows the text of an entry the console wrote as text", () => {
    const entry = adaptAuditLog({
      ...log,
      metadata: { details: "Domain added", status: "success" },
    })
    expect(entry.details).toBe("Domain added")
  })
})

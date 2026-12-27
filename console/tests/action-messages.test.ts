import { describe, expect, test } from "bun:test"

import { actionMessage } from "@/lib/action-messages"

describe("the toast after a write", () => {
  test("names what happened, with the closest match of the path", () => {
    expect(actionMessage("POST", "/projects")).toBe("Project created")
    expect(actionMessage("PATCH", "/services/a%2Fb")).toBe("Service saved")
    expect(actionMessage("DELETE", "/nodes/n1?force=true")).toBe("Node removed")
    expect(actionMessage("DELETE", "/nodes/n1/drain")).toBe("Drain ended")
    expect(actionMessage("PUT", "/settings/user_invites")).toBe("Invites saved")
    expect(actionMessage("PUT", "/settings/s3_buckets")).toBe("Settings saved")
    expect(
      actionMessage("DELETE", "/services/s/volume-backups/configs/c")
    ).toBe("Backup schedule deleted")
    expect(actionMessage("DELETE", "/services/s/volume-backups/b")).toBe(
      "Backup deleted"
    )
  })

  // A refused licence also removes Tako Pro, and a success notice would hide the reason.
  test("the removal of Tako Pro stays silent", () => {
    expect(actionMessage("DELETE", "/fugu/pro?purge=false")).toBeUndefined()
  })

  test("reads, checks and sign-in stay silent", () => {
    for (const [method, path] of [
      ["GET", "/projects"],
      ["POST", "/auth/login"],
      ["POST", "/auth/logout"],
      ["POST", "/nodes/enroll-token"],
      ["POST", "/services/s/domains/dns-check"],
      ["POST", "/services/s/image-check"],
      ["POST", "/settings/s3/test"],
    ]) {
      expect(actionMessage(method, path)).toBeUndefined()
    }
  })
})

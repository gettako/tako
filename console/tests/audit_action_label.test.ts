import { describe, expect, test } from "bun:test"

import { auditActionLabel } from "@/lib/adapters"

describe("auditActionLabel", () => {
  test.each([
    ["deploy_service", "Deploy service"],
    ["enable_2fa", "Enable 2FA"],
    ["connect_github_app", "Connect GitHub App"],
    ["upgrade_node_traefik", "Upgrade node Traefik"],
    ["install_fugu", "Install Fugu"],
    ["2FA Disabled", "2FA Disabled"],
    ["", ""],
  ])("%s", (action, label) => expect(auditActionLabel(action)).toBe(label))
})

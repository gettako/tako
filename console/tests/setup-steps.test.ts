import { describe, expect, test } from "bun:test"

import { setupSteps } from "@/lib/setup-steps"

const snapshot = { state: "none", scheduled: false } as const
const empty = {
  nodes: [],
  projects: [],
  services: [],
  consoleDomain: { domain: "" },
  backups: { snapshot },
  user: { twoFactorEnabled: false },
}
const done = (input: Partial<Parameters<typeof setupSteps>[0]>) =>
  setupSteps({ ...empty, ...input })
    .filter((step) => step.done)
    .map((step) => step.id)

describe("setup steps", () => {
  test("nothing is done on an empty cluster", () => {
    expect(done({})).toEqual([])
  })

  test("a service that never deployed, or failed to, is added but not deployed", () => {
    for (const status of ["not deployed", "deploying", "failed"] as const) {
      expect(done({ services: [{ status }] })).toEqual(["service"])
    }
    expect(done({ services: [{ status: "stopped" }] })).toEqual([
      "service",
      "deploy",
    ])
  })

  test("everything is done on a finished cluster", () => {
    expect(
      done({
        nodes: [{ id: "n" }],
        projects: [{ id: "p" }],
        services: [
          {
            status: "running",
            domains: [{ domain: "shop.example.com" }] as never,
          },
        ],
        consoleDomain: { domain: "tako.example.com" },
        backups: { snapshot: { ...snapshot, scheduled: true } },
        user: { twoFactorEnabled: true },
      })
    ).toHaveLength(8)
  })
})

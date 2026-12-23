import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

const CASES = [
  {
    name: "one commit behind",
    version: { updateStatus: "available", commitsBehind: 1 },
    badge: "1 commit behind",
    note: false,
  },
  {
    name: "several commits behind",
    version: { updateStatus: "available", commitsBehind: 4 },
    badge: "4 commits behind",
    note: false,
  },
  {
    name: "a newer release",
    version: { updateStatus: "available" },
    badge: "v0.6.4 available",
    note: true,
  },
  {
    name: "up to date",
    version: { updateStatus: "up_to_date" },
    badge: "Up to date",
    note: false,
  },
  {
    name: "unknown",
    version: { updateStatus: "unknown" },
    badge: "Update status unknown",
    note: true,
  },
]

for (const { name, version, badge, note } of CASES) {
  test(`the update status is said once: ${name}`, async ({ page }) => {
    await mockApi(page, { authenticated: true })
    await page.route("**/api/v1/system/version", (route) =>
      route.fulfill({
        json: {
          currentVersion: "v0.6.3",
          latestVersion: "v0.6.4",
          updateAvailable: version.updateStatus === "available",
          releaseNotes: "A note from the server.",
          ...version,
        },
      })
    )
    await page.goto("/settings")
    await expect(page.getByText(badge, { exact: true })).toBeVisible()
    await expect(page.getByText("A note from the server.")).toHaveCount(
      note ? 1 : 0
    )
  })
}

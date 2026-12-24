import { expect, test, type Page } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

async function openOverview(page: Page, settings: object, snapshots: object) {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/settings", (route) =>
    route.fulfill({ json: settings })
  )
  await page.route("**/api/v1/backups/snapshots", (route) =>
    route.fulfill({ json: snapshots })
  )
  await page.goto("/settings")
}

function snapshot(id: string, status: string, hoursAgo: number) {
  return {
    id,
    filename: `${id}.db`,
    sizeBytes: 1024,
    sizeMb: 0,
    checksum: "abc",
    status,
    createdAt: new Date(Date.now() - hoursAgo * 3_600_000).toISOString(),
  }
}

test("the settings overview warns about a missing snapshot, not about optional settings", async ({
  page,
}) => {
  await openOverview(page, {}, [])
  await expect(
    page.getByRole("button", { name: "Domain Not set" })
  ).toBeVisible()
  await expect(
    page.getByRole("button", { name: "Last snapshot None yet No schedule" })
  ).toBeVisible()
  await expect(page.locator("main .text-amber-500")).toHaveText("None yet")

  await page.getByRole("button", { name: "Notifications Off" }).click()
  await expect(page).toHaveURL(/#notifications$/)
})

test("the settings overview shows the newest snapshot that completed", async ({
  page,
}) => {
  await openOverview(page, {}, [
    snapshot("old", "completed", 30),
    snapshot("failed", "failed", 1),
    snapshot("new", "completed", 3),
  ])
  await expect(
    page.getByRole("button", { name: "Last snapshot 3h ago" })
  ).toBeVisible()
  await expect(page.locator("main .text-amber-500")).toHaveCount(0)
})

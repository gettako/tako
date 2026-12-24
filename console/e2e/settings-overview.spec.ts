import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

test("the settings overview lists each section once and warns only about problems", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/settings", (route) => route.fulfill({ json: {} }))
  await page.route("**/api/v1/registries", (route) =>
    route.fulfill({ json: [] })
  )
  await page.route("**/api/v1/backups/snapshots", (route) =>
    route.fulfill({ json: [] })
  )
  await page.goto("/settings")

  const list = page.locator("main ul").filter({ hasText: "Cluster Domain" })
  await expect(list.getByRole("button")).toHaveText([
    /^Team/,
    "Docker RegistriesNone",
    "S3 Object StorageNone",
    "Git ProvidersNot connected",
    "Backups & SnapshotsNone yet",
    "Cluster DomainNot set",
    "NotificationsOff",
  ])
  await expect(list.locator(".text-amber-500")).toHaveText("None yet")
  await expect(page.getByText(/need attention/)).toHaveCount(0)

  await list.getByRole("button", { name: "Configure Notifications" }).click()
  await expect(page).toHaveURL(/#notifications$/)
})

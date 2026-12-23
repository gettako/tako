import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

test("the sidebar shows the version, and marks it only when an update is out", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  let updateAvailable = false
  await page.route("**/api/v1/system/version", (route) =>
    route.fulfill({
      json: { currentVersion: "v0.6.0", latestVersion: "", updateAvailable },
    })
  )
  await page.goto("/projects")
  const version = page.getByRole("link", { name: "v0.6.0" })
  await expect(version).toBeVisible()
  await expect(version).not.toContainText("Update")

  updateAvailable = true
  await page.reload()
  await expect(version).toContainText("Update")

  await page.getByRole("button", { name: /sidebar/i }).click()
  await expect(
    page.getByRole("link", { name: "v0.6.0, update available" })
  ).toBeVisible()
  await page.getByRole("button", { name: /sidebar/i }).click()
  await version.click()
  await expect(page).toHaveURL(/\/settings/)
})

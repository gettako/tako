import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

test("the open tab of the profile page survives a reload", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await page.goto("/profile")
  const tabs = page.getByRole("navigation", { name: "Profile Sections" })
  const active = tabs.locator("[aria-current=true]")
  await expect(active).toHaveText("General Profile")

  await tabs.getByRole("button", { name: "Active Sessions" }).click()
  await expect(page).toHaveURL(/\/profile\?tab=sessions$/)
  await page.reload()
  await expect(active).toContainText("Active Sessions")

  await page.goBack()
  await expect(active).toHaveText("General Profile")
})

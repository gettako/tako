import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

test("the open tab of the profile page survives a reload", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await page.goto("/profile")
  const tabs = page.getByRole("navigation", { name: "Profile sections" })
  const active = tabs.locator("[aria-current=true]")
  await expect(active).toHaveText("General profile")

  await tabs.getByRole("button", { name: "Active sessions" }).click()
  await expect(page).toHaveURL(/\/profile\?tab=sessions$/)
  await page.reload()
  await expect(active).toContainText("Active sessions")

  await page.goBack()
  await expect(active).toHaveText("General profile")
})

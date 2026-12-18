import { expect, test } from "@playwright/test"

import { mockApi, MOCK_NODE, MOCK_PROJECT } from "./fixtures/mock-api"

test.describe("Authenticated dashboard", () => {
  test.beforeEach(async ({ page }) => {
    await mockApi(page, { authenticated: true })
  })

  test("loads the dashboard with live data", async ({ page }) => {
    await page.goto("/dashboard")
    await expect(page).toHaveURL(/\/dashboard$/)
    await expect(page.getByText(MOCK_NODE.name).first()).toBeVisible()
  })

  test("navigates to Projects via the sidebar and lists the mocked project", async ({
    page,
  }) => {
    await page.goto("/dashboard")
    await page.getByRole("link", { name: "Projects" }).first().click()
    await expect(page).toHaveURL(/\/projects$/)
    await expect(page.getByText(MOCK_PROJECT.name).first()).toBeVisible()
  })

  test("navigates to Nodes via the sidebar and lists the mocked node", async ({
    page,
  }) => {
    await page.goto("/dashboard")
    await page.getByRole("link", { name: "Nodes" }).first().click()
    await expect(page).toHaveURL(/\/nodes$/)
    await expect(page.getByText(MOCK_NODE.name).first()).toBeVisible()
  })

  test("opens the profile page from the user menu route", async ({ page }) => {
    await page.goto("/profile")
    await expect(page).toHaveURL(/\/profile$/)
  })

  test("opens settings without crashing", async ({ page }) => {
    await page.goto("/settings")
    await expect(page).toHaveURL(/\/settings$/)
  })

  test("opens audit logs without crashing", async ({ page }) => {
    await page.goto("/audit-logs")
    await expect(page).toHaveURL(/\/audit-logs$/)
  })
})

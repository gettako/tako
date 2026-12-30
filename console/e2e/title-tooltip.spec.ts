import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

test("a title shows as a tooltip of the console, and is put back after", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.goto("/dashboard")
  const button = page.getByRole("button", { name: "Collapse Sidebar" })
  const tooltip = page.locator("[data-slot=tooltip-content]")
  await expect(button).toHaveAttribute("title", "Collapse Sidebar")

  await button.hover()
  await expect(tooltip).toHaveText("Collapse Sidebar")
  await expect(button).not.toHaveAttribute("title")

  await page.mouse.move(700, 500)
  await expect(tooltip).toHaveCount(0)
  await expect(button).toHaveAttribute("title", "Collapse Sidebar")

  // The title follows the state of the button.
  await button.click()
  await page.mouse.move(700, 500)
  await page.getByRole("button", { name: "Expand Sidebar" }).hover()
  await expect(tooltip).toHaveText("Expand Sidebar")
})

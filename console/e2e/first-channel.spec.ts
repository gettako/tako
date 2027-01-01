import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

// #689: the fields waited for a switch that is off on a new installation.
test("the first channel turns alerts on", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  const sent: unknown[] = []
  await page.route("**/api/v1/settings/platform_settings", (route) => {
    if (route.request().method() !== "PUT") return route.fallback()
    const { value } = route.request().postDataJSON()
    sent.push(value.notificationsEnabled)
    // Like the server, which knows that the first channel is new.
    const stored = { ...value, notificationsEnabled: sent.length === 1 }
    return route.fulfill({
      json: { key: "platform_settings", value: JSON.stringify(stored) },
    })
  })

  await page.goto("/settings#notifications")
  const dispatch = page.getByRole("checkbox", {
    name: "Global notification dispatch",
  })
  const save = page.getByRole("button", { name: "Save Notification Settings" })
  const off = page.getByText("Notifications are off")
  await expect(dispatch).not.toBeChecked()
  await expect(off).toBeVisible()

  await page
    .getByLabel("Webhook URL", { exact: true })
    .fill("https://hooks.example.com/tako")
  await save.click()
  await expect(dispatch).toBeChecked()
  await expect(off).toHaveCount(0)

  await dispatch.uncheck()
  await save.click()
  await expect(off).toBeVisible()
  await expect(dispatch).not.toBeChecked()
  expect(sent).toEqual([false, false])
})

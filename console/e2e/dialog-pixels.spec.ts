import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT } from "./fixtures/mock-api"

// At half a pixel every 1px border in the dialog is drawn blurred and looks thick.
test("a dialog is centered without moving it by half its height", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  for (const height of [900, 901]) {
    await page.setViewportSize({ width: 1441, height })
    await page.goto(`/projects/${MOCK_PROJECT.id}`)
    await page.getByRole("button", { name: "New Service" }).first().click()
    const dialog = page.getByRole("dialog")
    for (const tab of ["Application", "Container Image", "Compose"]) {
      await dialog.getByRole("tab", { name: tab }).click()
      // Without a translate the browser snaps the borders to whole pixels.
      await expect(dialog).toHaveCSS("translate", "none")
    }
  }
})

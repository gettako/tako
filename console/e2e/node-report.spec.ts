import { expect, test } from "@playwright/test"

import { mockApi, MOCK_NODE } from "./fixtures/mock-api"

test("an admin copies a report about a node", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"])
  await mockApi(page, { authenticated: true })
  let asked = 0
  await page.route("**/api/v1/nodes/*/diagnostics", (route) => {
    asked++
    return asked === 1
      ? route.fulfill({ status: 500, json: { error: "database is locked" } })
      : route.fulfill({
          json: { report: `# Tako node report\n\nNumber ${asked}` },
        })
  })
  await page.goto(`/nodes/${MOCK_NODE.id}`)
  const open = async () => {
    await page.getByRole("button", { name: "Actions" }).click()
    await page.getByRole("menuitem", { name: "Diagnostics" }).click()
  }
  await open()
  const dialog = page.getByRole("dialog", { name: "Diagnostics" })
  await expect(dialog.getByRole("alert")).toContainText("database is locked")
  await expect(
    dialog.getByRole("button", { name: "Copy Report" })
  ).toBeDisabled()
  await dialog.getByRole("button", { name: "Check Again" }).click()
  await expect(dialog.getByLabel("Report")).toContainText("Number 2")
  await dialog.getByRole("button", { name: "Copy Report" }).click()
  await expect(dialog.getByRole("button", { name: "Copied" })).toBeVisible()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
    "# Tako node report\n\nNumber 2"
  )
  // Opened again, it measures again.
  await page.keyboard.press("Escape")
  await expect(dialog).toBeHidden()
  await open()
  await expect(dialog.getByLabel("Report")).toContainText("Number 3")
})

import { expect, test } from "@playwright/test"

import { MOCK_PROJECT, MOCK_SERVICE, mockApi } from "./fixtures/mock-api"

test("the Fugu settings of a service open in a dialog and close once saved", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  let settings = {
    mode: "off",
    profile: "standard",
    failClosed: false,
    ban: "",
    exclusions: [],
  }
  let fails = true
  await page.route("**/api/v1/services/*/fugu", (route) => {
    if (route.request().method() === "PUT") {
      if (fails) {
        fails = false
        return route.fulfill({ status: 500, json: { error: "disk is full" } })
      }
      settings = route.request().postDataJSON()
    }
    return route.fulfill({
      json: {
        ...settings,
        bans: [],
        node: { installed: true, applying: false, usage: {}, rules: {} },
      },
    })
  })
  await page.route("**/api/v1/fugu/events*", (route) =>
    route.fulfill({ json: [] })
  )
  await page.goto(
    `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}?tab=fugu`
  )
  const panel = page.getByRole("region", { name: "Protection" })
  await expect(panel.getByRole("heading")).toHaveText("Off")
  await expect(
    panel.getByRole("button", { name: "Test Protection" })
  ).toHaveCount(0)

  await panel.getByRole("button", { name: "Settings" }).click()
  const dialog = page.getByRole("dialog")
  const save = dialog.getByRole("button", { name: "Save" })
  await expect(save).toBeDisabled()
  await dialog.getByRole("button", { name: "Block" }).click()
  await save.click()
  // A change that was not saved stays.
  await expect(dialog.getByRole("alert")).toContainText("disk is full")
  await save.click()
  await expect(dialog).toBeHidden()
  await expect(panel.getByRole("heading")).toHaveText("Block, Standard")
  await expect(
    panel.getByRole("button", { name: "Test Protection" })
  ).toBeEnabled()
})

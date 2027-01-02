import { expect, test } from "@playwright/test"

import { MOCK_PROJECT, MOCK_SERVICE, mockApi } from "./fixtures/mock-api"

test("the Fugu tab of a service opens on what matters and keeps a change", async ({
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
  await page.route("**/api/v1/services/*/fugu", (route) => {
    if (route.request().method() === "PUT") {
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
  const section = (name: string) =>
    page
      .getByRole("group", { name: "Fugu sections" })
      .getByRole("button", { name })
  const block = page
    .getByRole("group", { name: "Mode" })
    .getByRole("button", { name: "Block" })
  const save = page.getByRole("button", { name: "Save", exact: true })

  // Nothing is checked yet, so it opens on the settings.
  await expect(section("Settings")).toHaveAttribute("aria-pressed", "true")
  await block.click()
  await section("Requests").click()
  await expect(page.getByText("No attacks recorded")).toBeVisible()
  await expect(save).toBeHidden()
  await section("Settings").click()
  await expect(block).toHaveAttribute("aria-pressed", "true")
  await save.click()
  await expect(save).toBeDisabled()
  await expect(section("Settings")).toHaveAttribute("aria-pressed", "true")

  await section("Requests").click()
  await expect(page.getByText("Block, Standard", { exact: true })).toBeVisible()
  await page.goto(
    `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}?tab=fugu`
  )
  await expect(page.getByText("No attacks recorded")).toBeVisible()
  await section("Rules").click()
  await expect(page).toHaveURL(/tab=fugu&section=rules$/)
  await expect(page.getByRole("region", { name: "Rules" })).toBeVisible()
})

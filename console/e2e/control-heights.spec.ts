import { expect, test, type Locator } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

const height = async (control: Locator) => (await control.boundingBox())?.height

test("a field is 36px, in a toolbar 32px", async ({ page }) => {
  await mockApi(page)
  await page.goto("/projects")
  const search = page.getByLabel("Search projects")
  await expect(search).toBeVisible()
  expect(await height(search)).toBe(36)

  await page.goto("/live")
  const requests = page.getByLabel("Search requests")
  await expect(requests).toBeVisible()
  expect(await height(requests)).toBe(32)
  expect(await height(page.getByRole("combobox").first())).toBe(32)
})

test("the fields and buttons of the login page share one height", async ({
  page,
}) => {
  await mockApi(page, { authenticated: false })
  await page.goto("/login")
  for (const control of [
    page.getByLabel("Email"),
    page.getByLabel("Password", { exact: true }),
    page.getByRole("button", { name: "Sign in", exact: true }),
    page.getByRole("button", { name: "Sign in with Passkey" }),
  ]) {
    await expect(control).toBeVisible()
    expect(await height(control)).toBe(44)
  }
})

test("a select and an input beside it look the same", async ({ page }) => {
  await mockApi(page)
  await page.goto("/settings#backups")
  const select = page.getByRole("combobox").first()
  const input = page.locator("main [data-slot=input]").first()
  await expect(select).toBeVisible()
  await expect(input).toBeVisible()
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 800 })
    const look = (control: Locator) =>
      control.evaluate((el) => {
        const { height, fontSize, borderRadius } = getComputedStyle(el)
        return { height, fontSize, borderRadius }
      })
    // The text of the select changes its size in a transition.
    await expect(async () =>
      expect(await look(select)).toEqual(await look(input))
    ).toPass({ timeout: 5000 })
  }
})

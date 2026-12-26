import { expect, test, type Page } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

const pageColor = (page: Page) =>
  page.evaluate(() => getComputedStyle(document.body).backgroundColor)

const WHITE = "rgb(255, 255, 255)"
const NIGHT = "rgb(17, 26, 44)"
const CREAM = "rgb(243, 238, 233)"
const MADAKO = "rgb(43, 23, 20)"

for (const scheme of ["light", "dark"] as const) {
  test(`the theme picked on the profile page is kept, ${scheme}`, async ({
    page,
  }) => {
    const [first, second] =
      scheme === "light" ? [WHITE, CREAM] : [NIGHT, MADAKO]
    await page.emulateMedia({ colorScheme: scheme })
    await mockApi(page, { authenticated: true })
    await page.goto("/profile")

    const night = page.getByRole("radio", { name: "Paper and Night" })
    const madako = page.getByRole("radio", { name: "Cream and Madako" })
    await expect(night).toBeChecked()
    expect(await pageColor(page)).toBe(first)

    await madako.check()
    expect(await pageColor(page)).toBe(second)

    await page.reload()
    await expect(madako).toBeChecked()
    expect(await pageColor(page)).toBe(second)

    await page.goto("/nodes")
    expect(await pageColor(page)).toBe(second)

    await page.goto("/profile")
    await night.check()
    await page.reload()
    await expect(night).toBeChecked()
    expect(await pageColor(page)).toBe(first)
  })
}

test("a saved theme does not wait for the scripts of the page", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.addInitScript(() => localStorage.setItem("tako_palette", "madako"))
  await page.route("**/_next/static/**/*.js*", (route) => route.abort())
  await page.goto("/profile", { waitUntil: "domcontentloaded" })
  await expect(page.locator("html")).toHaveAttribute("data-palette", "madako")
})

test("an unknown saved theme falls back to the default", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await page.addInitScript(() => localStorage.setItem("tako_palette", "x"))
  await page.goto("/profile")
  await expect(
    page.getByRole("radio", { name: "Paper and Night" })
  ).toBeChecked()
})

test("Slate has its own shapes, from the stylesheet alone", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.goto("/profile")
  const sidebar = page.locator("aside.tk-frame")
  const main = page.locator("main")
  const tab = page.getByRole("button", { name: "General Profile" })
  const flat = await sidebar.evaluate(
    (e) => getComputedStyle(e).backgroundImage
  )
  expect(flat).toBe("none")

  await page.getByRole("radio", { name: "Slate" }).check()
  await page.reload()
  await expect(page.getByRole("radio", { name: "Slate" })).toBeChecked()
  await expect(main).toHaveCSS("background-color", "rgb(237, 240, 243)")
  await expect(sidebar).toHaveCSS("background-color", "rgb(29, 41, 61)")
  await expect(sidebar.getByLabel("Tako", { exact: true })).toHaveCSS(
    "color",
    "rgb(244, 231, 225)"
  )
  await expect(tab.getByText("General Profile")).toHaveCSS(
    "color",
    "rgb(49, 65, 88)"
  )
})

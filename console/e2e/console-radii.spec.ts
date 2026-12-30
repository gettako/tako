import { expect, test, type Locator } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

function radius(locator: Locator) {
  return locator.evaluate((element) => {
    const style = getComputedStyle(element)
    return [
      style.borderTopLeftRadius,
      style.borderTopRightRadius,
      style.borderBottomRightRadius,
      style.borderBottomLeftRadius,
    ]
  })
}

for (const { width, height } of [
  { width: 1440, height: 900 },
  { width: 390, height: 844 },
]) {
  test(`the account button keeps its radius while open at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height })
    await mockApi(page)
    await page.goto("/dashboard")
    const account = page.getByTitle("Account profile & options")
    await expect(account).toHaveAttribute("aria-expanded", "false")
    const closed = await radius(account)
    await account.click()
    await expect(account).toHaveAttribute("aria-expanded", "true")
    await account.evaluate((element) =>
      Promise.allSettled(
        element.getAnimations().map((animation) => animation.finished)
      )
    )
    expect(await radius(account)).toEqual(closed)
  })

  test(`Danger Zone uses the service settings panel radius at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height })
    await mockApi(page)
    const service = `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}?tab=settings`
    const panel = (title: string) =>
      page
        .getByRole("heading", { name: title, exact: true })
        .locator("xpath=ancestor::*[@data-slot='section-header']/parent::*")
    await page.goto(`${service}&section=general`)
    const general = page
      .locator("[data-slot=section-header]")
      .first()
      .locator("..")
    await expect(general).toBeVisible()
    const expected = await radius(general)
    await page.goto(`${service}&section=danger`)
    await expect(panel("Danger zone")).toBeVisible()
    expect(await radius(panel("Danger zone"))).toEqual(expected)
  })
}

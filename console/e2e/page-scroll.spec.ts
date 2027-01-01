import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

// Labels for screen readers are absolute. One that is placed against the document instead of
// the page area makes the whole window scroll, and the sidebar with it.
for (const width of [1280, 390]) {
  test(`only the page area scrolls at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 600 })
    await mockApi(page, { authenticated: true })
    await page.route("**/api/v1/alerts", (route) =>
      route.fulfill({
        json: {
          firing: [],
          rules: ["node_disk", "node_memory", "node_offline"].map((id) => ({
            id,
            enabled: true,
            threshold: 85,
            minutes: 5,
            firing: [],
          })),
          deliveryFailures: [],
        },
      })
    )

    await page.goto("/settings#notifications")
    const field = page.getByRole("spinbutton", {
      name: "Node disk is full: threshold",
    })
    await expect(field).toBeVisible()
    // An element that is still moving in holds the labels, and hides the fault.
    await expect
      .poll(() =>
        field.evaluate((el) => {
          let moving = 0
          for (let at = el.parentElement; at; at = at.parentElement)
            if (getComputedStyle(at).transform !== "none") moving++
          return moving
        })
      )
      .toBe(0)
    expect(
      await page.evaluate(() => ({
        page: document.querySelector("main")!.scrollHeight > innerHeight,
        window: document.documentElement.scrollHeight - innerHeight,
      }))
    ).toEqual({ page: true, window: 0 })
  })
}

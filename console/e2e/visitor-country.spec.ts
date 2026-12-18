import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

test.describe("Visitor countries on /live", () => {
  test("is not offered when the server has no country database", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })
    await page.route("**/api/v1/ingress/visitor-country", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ available: false, enabled: false }),
      })
    )
    await page.goto("/live")
    await expect(
      page.getByText("Not on the map").or(page.getByText("LIVE")).first()
    ).toBeVisible()
    await expect(
      page.getByRole("button", { name: /Visitor countries/ })
    ).toHaveCount(0)
  })

  test("turns on with credit shown, and sends the setting", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })
    let enabled = false
    let put: unknown = null
    await page.route("**/api/v1/ingress/visitor-country", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          available: true,
          enabled,
          attribution: "IP geolocation by DB-IP.com (CC BY 4.0)",
        }),
      })
    )
    await page.route("**/api/v1/settings/live_map_settings", (route, req) => {
      put = req.postDataJSON()
      enabled = (put as { value: { visitorCountry: boolean } }).value
        .visitorCountry
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: "{}",
      })
    })

    await page.goto("/live")
    const toggle = page.getByRole("button", { name: /Visitor countries/ })
    await expect(toggle).toHaveAttribute("aria-pressed", "false")
    await expect(page.getByText(/DB-IP\.com/)).toHaveCount(0)

    await toggle.click()
    await expect.poll(() => put).toEqual({ value: { visitorCountry: true } })
    await expect(toggle).toHaveAttribute("aria-pressed", "true")
    await expect(page.getByText(/DB-IP\.com/)).toBeVisible()
  })
})

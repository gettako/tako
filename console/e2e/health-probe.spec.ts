import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

test("a failed health probe reads as an error, not as a success", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const message = "HTTP GET /health on port 80 returned unhealthy status 502."
  await page.route(
    `**/api/v1/services/${MOCK_SERVICE.id}/health-check/test`,
    (route) =>
      route.fulfill({
        json: {
          ok: false,
          status: 502,
          latencyMs: 12,
          error: message,
          message,
        },
      })
  )
  await page.goto(
    `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}?tab=settings`
  )
  await page.getByRole("button", { name: "Health Checks" }).click()
  await page
    .getByRole("button", { name: "Toggle periodic health checks" })
    .click()
  await page.getByRole("button", { name: "Test Health Probe Now" }).click()
  await expect(
    page.getByRole("alert").filter({ hasText: message })
  ).toBeVisible()
})

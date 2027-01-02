import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

// #541
test("names published ports that go around what protects a service", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const service = { ...MOCK_SERVICE, openPorts: ["8080", "9000"] }
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({ json: [service] })
  )
  await page.route(`**/api/v1/services/${MOCK_SERVICE.id}`, (route) =>
    route.fulfill({ json: service })
  )
  await page.route("**/api/v1/services/*/rate-limit", (route) =>
    route.fulfill({ json: { average: 0, burst: 0 } })
  )
  await page.route("**/api/v1/fugu/events*", (route) =>
    route.fulfill({ json: [] })
  )
  await page.route("**/api/v1/services/*/fugu", (route) =>
    route.fulfill({
      json: {
        mode: "off",
        profile: "standard",
        failClosed: false,
        ban: "",
        exclusions: [],
        bans: [],
        node: {
          installed: true,
          applying: false,
          queued: false,
          removing: false,
          error: "",
          usage: {},
          rules: {},
        },
      },
    })
  )
  const url = `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`
  const warning = (what: string) =>
    page.getByText(`without ${what} on published ports 8080, 9000.`)

  await page.goto(`${url}?tab=fugu`)
  await expect(page.getByText("Requests are not checked.")).toBeVisible()
  await expect(warning("Fugu")).toHaveCount(0)
  await page.getByRole("button", { name: "Settings", exact: true }).click()
  await page.getByText("Block", { exact: true }).click()
  await expect(warning("Fugu")).toBeVisible() // before saving

  await page.goto(url)
  await page.getByRole("button", { name: "Service Settings" }).click()
  await page
    .getByRole("button", { name: /Domains & Ports/ })
    .first()
    .click()
  const limit = page.locator("form", {
    has: page.getByRole("heading", { name: "Rate Limit" }),
  })
  await expect(warning("this limit")).toHaveCount(0)
  await limit.getByText("On", { exact: true }).click()
  await expect(warning("this limit")).toBeVisible()

  await page.getByRole("button", { name: /^Password protection for/ }).click()
  await expect(warning("the password")).toBeVisible()
})

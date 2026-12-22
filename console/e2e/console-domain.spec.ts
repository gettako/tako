import { expect, test, type Page } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

/** Answers like the server: a record is verified only for the address it points at. */
async function mockDomain(page: Page) {
  await mockApi(page, { authenticated: true })
  const state = {
    saveStatus: 200,
    saves: 0,
    stored: { domain: "old.example.com" } as Record<string, unknown>,
  }
  await page.route("**/api/v1/settings", (route) =>
    route.fulfill({ json: { domain_settings: state.stored } })
  )
  await page.route("**/api/v1/settings/**", (route) => {
    const request = route.request()
    const body = request.postDataJSON()
    const call = `${request.method()} ${new URL(request.url()).pathname}`
    if (call === "POST /api/v1/settings/domain/verify" && body.domain) {
      const dnsVerified = body.expectedIp === "198.51.100.42"
      return route.fulfill({
        json: {
          domain: body.domain,
          valid: true,
          dnsVerified,
          message: dnsVerified
            ? "DNS points to 198.51.100.42."
            : `No DNS A record found for ${body.domain}.`,
        },
      })
    }
    if (call === "PUT /api/v1/settings/domain_settings" && body.value) {
      state.saves++
      return state.saveStatus === 200
        ? route.fulfill({ json: {} })
        : route.fulfill({
            status: state.saveStatus,
            json: { error: "database is locked" },
          })
    }
    return route.fulfill({ status: 404, json: { error: "not mocked" } })
  })
  await page.goto("/settings#domain")
  const input = page.getByPlaceholder("e.g. tako.example.com")
  await expect(input).toHaveValue("old.example.com")
  await input.fill("console.example.com")
  return state
}

// #309
test("a domain without a DNS record is not shown as verified", async ({
  page,
}) => {
  await mockDomain(page)
  await page.getByRole("button", { name: "Verify DNS & SSL" }).click()
  const result = page
    .getByText("No DNS A record found for console.example.com.")
    .locator("..")
  await expect(result).toHaveClass(/text-destructive/)

  // The address the page tells the user to point at is the one checked.
  await page.getByRole("button", { name: /Need a custom DNS IP/ }).click()
  await page.getByPlaceholder("e.g. 198.51.100.42").fill("198.51.100.42")
  await page.getByRole("button", { name: "Verify DNS & SSL" }).click()
  await expect(
    page.getByText("DNS points to 198.51.100.42.").locator("..")
  ).toHaveClass(/text-emerald-500/)
  await page.waitForLoadState("networkidle")
  await expect(page.getByPlaceholder("e.g. 198.51.100.42")).toHaveValue(
    "198.51.100.42"
  )
})

// #359
test("verifying another domain does not save it", async ({ page }) => {
  const state = await mockDomain(page)
  await page.getByRole("button", { name: "Verify DNS & SSL" }).click()
  await expect(page.getByText(/No DNS A record found/)).toBeVisible()
  await expect(page.getByPlaceholder("e.g. tako.example.com")).toHaveValue(
    "console.example.com"
  )
  await expect(page.getByText("Domain Settings Saved")).toHaveCount(0)
  expect(state.saves).toBe(0)

  await page.goto("/settings")
  await expect(
    page.getByRole("button", { name: "Configure Cluster Domain" })
  ).toContainText("old.example.com")
})

// #309
test("a failed domain save shows the reason", async ({ page }) => {
  const state = await mockDomain(page)
  state.saveStatus = 500
  await page.getByRole("button", { name: "Save Domain Settings" }).click()
  await expect(page.getByText("database is locked")).toBeVisible()
  await expect(page.getByText("Domain Settings Saved")).toHaveCount(0)
})

// #359: the server checks a saved domain on its own, some seconds later.
test("the check of a saved domain appears without a reload", async ({
  page,
}) => {
  await page.clock.install()
  const state = await mockDomain(page)
  await page.getByRole("button", { name: "Verify DNS & SSL" }).click()
  await expect(page.getByText(/No DNS A record found/)).toBeVisible()
  await page.getByRole("button", { name: "Save Domain Settings" }).click()
  await expect(page.getByText("Domain Settings Saved")).toBeVisible()
  const verified = page.getByText(/verified successfully for/)
  await expect(verified).toHaveCount(0)
  await expect(page.locator(".text-destructive")).toHaveCount(0)

  state.stored = { domain: "console.example.com", dnsVerified: true }
  await page.clock.runFor(15_000)
  await expect(verified).toHaveText(/console\.example\.com/)
})

import { expect, test } from "@playwright/test"

const LIVE_BASE_URL = process.env.TAKO_E2E_BASE_URL?.trim() || ""
const LIVE_EMAIL = process.env.TAKO_E2E_EMAIL?.trim() || ""
const LIVE_PASSWORD = process.env.TAKO_E2E_PASSWORD?.trim() || ""
const HAS_LIVE_ENV = Boolean(LIVE_BASE_URL && LIVE_EMAIL && LIVE_PASSWORD)

test.describe("Live full-stack console verification (opt-in)", () => {
  test.skip(
    !HAS_LIVE_ENV,
    "Set TAKO_E2E_BASE_URL, TAKO_E2E_EMAIL, and TAKO_E2E_PASSWORD to run live tests."
  )

  test("signs in and loads dashboard, projects, nodes, settings, and sessions cleanly", async ({
    page,
  }) => {
    const pageErrors: string[] = []
    const consoleErrors: string[] = []

    page.on("pageerror", (err) => {
      pageErrors.push(err.message)
    })
    page.on("console", (msg) => {
      if (msg.type() === "error") {
        consoleErrors.push(msg.text())
      }
    })

    // 1. Real sign-in
    await page.goto("/login")
    await page.getByLabel("Email").fill(LIVE_EMAIL)
    await page.getByLabel("Password", { exact: true }).fill(LIVE_PASSWORD)
    await page.getByRole("button", { name: /^login$/i }).click()

    await expect(page).toHaveURL(/\/dashboard$/, { timeout: 20_000 })
    await expect(
      page.getByRole("link", { name: "Projects" }).first()
    ).toBeVisible()
    // Clear expected pre-auth 401 probe from /login before asserting post-login console health
    consoleErrors.length = 0

    // 2. Projects page (read-only, never touches user services like foo/fastapi-service)
    await page.goto("/projects")
    await expect(page).toHaveURL(/\/projects$/)
    await expect(
      page.getByRole("heading", { name: /Projects/i }).first()
    ).toBeVisible({ timeout: 15_000 })

    // 3. Nodes page
    await page.goto("/nodes")
    await expect(page).toHaveURL(/\/nodes$/)
    await expect(page.getByText(/tako-master/i).first()).toBeVisible({
      timeout: 15_000,
    })

    // 4. Settings page
    await page.goto("/settings")
    await expect(page).toHaveURL(/\/settings$/)
    await expect(page.getByRole("main").first()).toBeVisible({
      timeout: 15_000,
    })

    // 5. Profile -> Active Sessions tab
    await page.goto("/profile")
    await expect(page).toHaveURL(/\/profile$/)
    await page.getByRole("button", { name: /Active Sessions/i }).click()
    await expect(
      page.getByRole("heading", { name: /Active sessions/i })
    ).toBeVisible({ timeout: 15_000 })

    expect(pageErrors).toEqual([])
    expect(consoleErrors).toEqual([])
  })
})

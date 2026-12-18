import { expect, test } from "@playwright/test"

import { mockApi, MOCK_USER } from "./fixtures/mock-api"

test.describe("RFC 6238 TOTP Two-Factor Authentication (#23)", () => {
  test("sets up, enables, and disables TOTP 2FA from Profile Security tab", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    let twoFactorEnabled = false
    const captured2faBodies: Array<Record<string, unknown>> = []

    await page.route("**/api/v1/auth/me", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          authenticated: true,
          user: { ...MOCK_USER, twoFactorEnabled },
        }),
      })
    )

    await page.route("**/api/v1/auth/2fa/setup", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          secret: "MZXW6YTBOI======",
          otpauthUrl:
            "otpauth://totp/Tako:operator@gettako.dev?secret=MZXW6YTBOI&issuer=Tako",
        }),
      })
    )

    await page.route("**/api/v1/auth/2fa", async (route, request) => {
      const body = request.postDataJSON() as Record<string, unknown>
      captured2faBodies.push(body)
      if (body.enabled === true && body.code === "123456") {
        twoFactorEnabled = true
        return route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({ enabled: true }),
        })
      }
      if (body.enabled === false && (body.code === "654321" || body.password)) {
        twoFactorEnabled = false
        return route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({ enabled: false }),
        })
      }
      return route.fulfill({
        status: 400,
        contentType: "application/json",
        body: JSON.stringify({ error: "Invalid TOTP verification code" }),
      })
    })

    await page.goto("/profile")
    await page.getByRole("button", { name: /Security & Credentials/i }).click()

    // Open 2FA setup modal -> displays secret from POST /auth/2fa/setup
    await page
      .getByRole("button", { name: /Enable 2FA|Set Up 2FA|Configure 2FA/i })
      .click()
    await expect(page.getByText("MZXW6YTBOI======")).toBeVisible()

    // Enter wrong code -> error shown
    await page.getByLabel("Verify 6-Digit Authenticator Code").fill("000000")
    await page.getByRole("button", { name: "Verify & Activate" }).click()
    await expect(
      page.getByRole("alert").filter({ hasText: /Invalid TOTP/i })
    ).toBeVisible()

    // Enter valid code -> enabled
    await page.getByLabel("Verify 6-Digit Authenticator Code").fill("123456")
    await page.getByRole("button", { name: "Verify & Activate" }).click()
    await expect(
      page.getByText(/2FA verified and enrolled successfully/i)
    ).toBeVisible()

    // Wait for modal to close, then disable with TOTP code
    await expect(
      page.getByRole("button", { name: /Disable 2FA/i })
    ).toBeVisible({
      timeout: 5000,
    })
    await page.getByRole("button", { name: /Disable 2FA/i }).click()
    await page.getByLabel("6-Digit Authenticator Code").fill("654321")
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Disable 2FA" })
      .click()

    expect(captured2faBodies).toContainEqual({ enabled: true, code: "123456" })
    expect(captured2faBodies).toContainEqual({ enabled: false, code: "654321" })
  })

  test("handles requiresTwoFactor login challenge, rejects invalid 401 code, and succeeds with valid code", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: false })

    let authed = false
    await page.route("**/api/v1/auth/me", (route) => {
      if (!authed) {
        return route.fulfill({
          status: 401,
          contentType: "application/json",
          body: JSON.stringify({ error: "Unauthorized" }),
        })
      }
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          authenticated: true,
          user: { ...MOCK_USER, twoFactorEnabled: true },
        }),
      })
    })

    await page.route("**/api/v1/auth/login", async (route, request) => {
      const body = request.postDataJSON() as {
        email?: string
        password?: string
        totpCode?: string
      }
      if (!body.totpCode) {
        return route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({ requiresTwoFactor: true }),
        })
      }
      if (body.totpCode !== "654321") {
        return route.fulfill({
          status: 401,
          contentType: "application/json",
          body: JSON.stringify({ error: "Invalid two-factor code" }),
        })
      }
      authed = true
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          token: "mock-2fa-token",
          user: { ...MOCK_USER, twoFactorEnabled: true },
        }),
      })
    })

    await page.goto("/login")
    await page.getByLabel("Email").fill(MOCK_USER.email)
    await page.getByLabel("Password").fill("correct-horse-battery")
    await page.getByRole("button", { name: /^login$/i }).click()

    // Challenge step appears
    await expect(
      page.getByRole("heading", { name: "Two-Factor Authentication" })
    ).toBeVisible()

    // Invalid code -> 401 error displayed cleanly
    await page.getByLabel("Authenticator Code").fill("111111")
    await page.getByRole("button", { name: "Verify & Login" }).click()
    await expect(
      page.getByRole("alert").filter({ hasText: /Invalid two-factor code/i })
    ).toBeVisible()

    // Valid code -> completes login and navigates to /dashboard
    await page.getByLabel("Authenticator Code").fill("654321")
    await page.getByRole("button", { name: "Verify & Login" }).click()
    await expect(page).toHaveURL(/\/dashboard$/)
  })
})

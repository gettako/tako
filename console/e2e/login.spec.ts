import { expect, test } from "@playwright/test"

import { mockApi, MOCK_USER } from "./fixtures/mock-api"

test.describe("Login", () => {
  test("shows validation errors for empty/invalid input", async ({ page }) => {
    await mockApi(page, { authenticated: false })
    await page.goto("/login")

    await expect(page.getByRole("heading", { name: "Sign In" })).toBeVisible()

    await page
      .getByRole("button", { name: /sign in|login/i })
      .first()
      .click()
    await expect(page.getByText("Email is required.")).toBeVisible()

    await page.getByLabel("Email").fill("not-an-email")
    await page.getByLabel("Password", { exact: true }).fill("short")
    await page
      .getByRole("button", { name: /sign in|login/i })
      .first()
      .click()
    await expect(page.getByText("Enter a valid email address.")).toBeVisible()
  })

  // #688: a password from before the rule of ten characters still signs in.
  test("sends a password of any length", async ({ page }) => {
    await mockApi(page, { authenticated: false })
    await page.goto("/login")

    await page.getByLabel("Email").fill(MOCK_USER.email)
    await page.getByLabel("Password", { exact: true }).fill("old")
    await page
      .getByRole("button", { name: /sign in|login/i })
      .first()
      .click()

    await expect(page.getByText("Invalid email or password.")).toBeVisible()
  })

  test("shows an error on invalid credentials", async ({ page }) => {
    await mockApi(page, { authenticated: false })
    await page.goto("/login")

    await page.getByLabel("Email").fill(MOCK_USER.email)
    await page.getByLabel("Password", { exact: true }).fill("wrong-password")
    await page
      .getByRole("button", { name: /sign in|login/i })
      .first()
      .click()

    await expect(page.getByText("Invalid email or password.")).toBeVisible()
    await expect(page).toHaveURL(/\/login$/)
  })

  test("redirects to the dashboard on successful login", async ({ page }) => {
    await mockApi(page, { authenticated: false })
    await page.goto("/login")

    await page.getByLabel("Email").fill(MOCK_USER.email)
    await page
      .getByLabel("Password", { exact: true })
      .fill("correct-horse-battery")
    await page
      .getByRole("button", { name: /sign in|login/i })
      .first()
      .click()

    await expect(page).toHaveURL(/\/dashboard$/)
    // #417: a script on the page must not be able to read the session.
    expect(
      await page.evaluate(() => JSON.stringify({ ...localStorage }))
    ).not.toContain("mock-token")
  })

  test("an already authenticated session is redirected away from /login", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })
    await page.goto("/login")

    await expect(page).toHaveURL(/\/dashboard$/)
  })
})

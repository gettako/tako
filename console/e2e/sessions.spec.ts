import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

test.describe("User sessions management", () => {
  test("lists sessions, revokes one cleanly, handles 404 gracefully, and revokes others", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    let sessions = [
      {
        id: "sess-current",
        userId: "user-1",
        ipAddress: "10.201.52.1",
        userAgent: "Chrome 134 on Linux",
        device: "Workstation Linux",
        location: "Local Network",
        current: true,
        lastActive: "Just now",
      },
      {
        id: "sess-mobile",
        userId: "user-1",
        ipAddress: "10.201.52.20",
        userAgent: "Tako Mobile",
        device: "Pixel 9 Mobile",
        location: "Tokyo, JP",
        current: false,
        lastActive: "5m ago",
      },
      {
        id: "sess-stale",
        userId: "user-1",
        ipAddress: "10.201.52.30",
        userAgent: "Tako CLI",
        device: "CLI Terminal",
        location: "Singapore, SG",
        current: false,
        lastActive: "2h ago",
      },
      {
        id: "sess-extra",
        userId: "user-1",
        ipAddress: "10.201.52.40",
        userAgent: "Firefox 132",
        device: "MacBook Pro",
        location: "Jakarta, ID",
        current: false,
        lastActive: "1d ago",
      },
    ]

    await page.route("**/api/v1/auth/sessions", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(sessions),
      })
    )

    await page.route("**/api/v1/auth/sessions/sess-mobile", (route) => {
      sessions = sessions.filter((s) => s.id !== "sess-mobile")
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ success: true }),
      })
    })

    await page.route("**/api/v1/auth/sessions/sess-stale", (route) => {
      // Simulate per-user 404 (already revoked or belongs to another user)
      sessions = sessions.filter((s) => s.id !== "sess-stale")
      return route.fulfill({
        status: 404,
        contentType: "application/json",
        body: JSON.stringify({ error: "Session not found" }),
      })
    })

    await page.route("**/api/v1/auth/sessions/revoke-others", (route) => {
      sessions = sessions.filter((s) => s.current)
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ success: true }),
      })
    })

    await page.goto("/profile")
    await page.getByRole("button", { name: /Active Sessions/i }).click()

    await expect(
      page.getByText("Workstation Linux", { exact: true })
    ).toBeVisible()
    await expect(
      page.getByText("Pixel 9 Mobile", { exact: true })
    ).toBeVisible()
    await expect(page.getByText("CLI Terminal", { exact: true })).toBeVisible()

    // 1. Revoke Pixel 9 Mobile (200)
    const mobileRow = page
      .locator("div.flex.items-center.justify-between", {
        hasText: "Pixel 9 Mobile",
      })
      .first()
    await mobileRow.getByRole("button", { name: "Revoke" }).click()
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Revoke Session" })
      .click()

    await expect(page.getByRole("status")).toContainText("Pixel 9 Mobile")
    await expect(
      page.getByText("Pixel 9 Mobile", { exact: true })
    ).not.toBeVisible()

    // 2. Revoke CLI Terminal (404 handled cleanly without crash & list refreshed)
    const staleRow = page
      .locator("div.flex.items-center.justify-between", {
        hasText: "CLI Terminal",
      })
      .first()
    await staleRow.getByRole("button", { name: "Revoke" }).click()
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Revoke Session" })
      .click()

    await expect(
      page.getByRole("alert").filter({ hasText: /Session not found/i })
    ).toContainText(/Session not found or already revoked/i)
    await expect(
      page.getByText("CLI Terminal", { exact: true })
    ).not.toBeVisible()

    // 3. Revoke All Other Sessions
    await page
      .getByRole("button", { name: "Revoke All Other Sessions" })
      .click()
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Revoke All Other Sessions" })
      .click()

    await expect(
      page.getByText(/No other active operator sessions found/i)
    ).toBeVisible()
    await expect(page.getByText("Workstation Linux")).toBeVisible()
  })
})

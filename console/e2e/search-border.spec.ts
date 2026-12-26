import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

for (const colorScheme of ["light", "dark"] as const) {
  test(`search fields and filters have the line of a card, ${colorScheme}`, async ({
    page,
  }) => {
    await page.emulateMedia({ colorScheme })
    await mockApi(page, { authenticated: true })
    await page.route("**/api/v1/audit-logs?*", (route) =>
      route.fulfill({
        json: [
          {
            id: "a1",
            actor: { id: "u1", name: "Operator", email: "op@example.com" },
            action: "create_project",
            targetType: "project",
            targetId: "p1",
            targetName: "Shop",
            ipAddress: "192.0.2.1",
            timestamp: "2026-01-01T00:00:00Z",
            category: "system",
            status: "success",
          },
        ],
      })
    )
    await page.goto("/audit-logs")

    const line = await page.evaluate(() => {
      const probe = document.createElement("div")
      probe.style.color = "var(--border)"
      document.body.append(probe)
      const { color } = getComputedStyle(probe)
      probe.remove()
      return color
    })
    const search = page.getByLabel("Search the audit log")
    await expect(search).toHaveCSS("border-top-color", line)
    await expect(
      page.getByRole("button", { name: "Search console" })
    ).toHaveCSS("border-top-color", line)
    const filters = page.locator("main").getByRole("combobox")
    await expect(filters).toHaveCount(3)
    for (const filter of await filters.all()) {
      await expect(filter).toHaveCSS("border-top-color", line)
    }

    await search.focus()
    await expect(search).not.toHaveCSS("border-top-color", line)
    await filters.first().click()
    await expect(filters.first()).not.toHaveCSS("border-top-color", line)
  })
}

import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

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

// The section menu on a phone had the heavier line of a form field.
for (const colorScheme of ["light", "dark"] as const) {
  test(`section menus have the line of a card, form selects that of a field, ${colorScheme}`, async ({
    page,
  }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await page.emulateMedia({ colorScheme })
    await mockApi(page, { authenticated: true })
    const color = (token: string) =>
      page.evaluate((token) => {
        const probe = document.createElement("div")
        probe.style.color = `var(${token})`
        document.body.append(probe)
        const { color } = getComputedStyle(probe)
        probe.remove()
        return color
      }, token)

    await page.goto("/settings#backups")
    const menu = page.getByRole("combobox", { name: "Settings section" })
    await expect(menu).toHaveCSS("border-top-color", await color("--border"))
    await expect(page.getByRole("combobox").nth(1)).toHaveCSS(
      "border-top-color",
      await color("--input")
    )
    await menu.click()
    await expect(menu).toHaveCSS("border-top-color", await color("--ring"))

    await page.goto(
      `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}?tab=settings`
    )
    await expect(
      page.getByRole("combobox", { name: "Service settings section" })
    ).toHaveCSS("border-top-color", await color("--border"))
  })
}

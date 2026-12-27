import { expect, test, type Page } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

const SERVICE_URL = `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`

/** Every header has one line between it and what follows, its own or that of the table, and no filled button. */
async function checkHeaders(page: Page) {
  const headers = page.locator("[data-slot=section-header]:not(:last-child)")
  await expect(page.locator("[data-slot=section-header]").first()).toBeVisible()
  await expect(async () => {
    const found = await headers.evaluateAll((all) =>
      all.map((header) => {
        const primary = document.createElement("div")
        primary.className = "bg-primary"
        document.body.append(primary)
        const fill = getComputedStyle(primary).backgroundColor
        primary.remove()
        const next = header.nextElementSibling
        const table = next?.matches("[data-slot=panel-table]") ? next : null
        return {
          title: header.querySelector("h2")?.textContent,
          lines:
            parseFloat(getComputedStyle(header).borderBottomWidth) +
            (table ? parseFloat(getComputedStyle(table).borderTopWidth) : 0),
          filled: [...header.querySelectorAll("a, button")]
            .filter((el) => getComputedStyle(el).backgroundColor === fill)
            .map((el) => el.textContent),
        }
      })
    )
    expect(found).toEqual(
      found.map(({ title }) => ({ title, lines: 1, filled: [] }))
    )
  }).toPass({ timeout: 5000 })
}

for (const section of [
  "general",
  "domains",
  "specs",
  "env",
  "volumes",
  "networking",
  "health",
  "backups",
  "danger",
]) {
  test(`the header of the service section ${section} looks like the others`, async ({
    page,
  }) => {
    await mockApi(page)
    await page.goto(`${SERVICE_URL}?tab=settings&section=${section}`)
    if (section === "domains") {
      // It comes after the others, once its settings are there.
      await expect(
        page.getByRole("heading", { name: "Rate limit" })
      ).toBeVisible()
    }
    await checkHeaders(page)
  })
}

for (const section of [
  "overview",
  "users",
  "registries",
  "storage",
  "git",
  "backups",
  "domain",
  "notifications",
]) {
  test(`the headers of the settings section ${section} look like the others`, async ({
    page,
  }) => {
    await mockApi(page)
    await page.goto(`/settings#${section}`)
    await checkHeaders(page)
  })
}

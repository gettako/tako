import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

const entry = (index: number) => ({
  id: `aud-${index}`,
  actor: { id: "usr-1", name: "Budi", email: "" },
  action: index === 250 ? "delete_project" : "deploy_service",
  targetType: "service",
  targetId: "api",
  targetName: "api",
  ipAddress: "",
  timestamp: "2026-01-01T00:00:00Z",
})

// #424
test("the audit log has pages and finds older entries", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  const log = Array.from({ length: 251 }, (_, i) => entry(i))
  await page.route("**/api/v1/audit-logs**", (route) => {
    const query = new URL(route.request().url()).searchParams
    const offset = Number(query.get("offset") ?? 0)
    const search = query.get("search") ?? ""
    return route.fulfill({
      json: log
        .filter((e) => e.action.includes(search))
        .slice(offset, offset + Number(query.get("limit"))),
    })
  })
  await page.goto("/audit-logs")
  const rows = page.getByRole("button", { name: /^Inspect audit record/ })
  await expect(rows).toHaveCount(50)
  const older = page.getByRole("button", { name: "Older" })
  await older.click()
  await expect(page.getByText("Page 2")).toBeVisible()
  await expect(rows).toHaveCount(50)

  const search = page.getByLabel("Search the audit log")
  await search.fill("delete_project")
  // Another list starts on its first page, and a single page has nothing to turn.
  await expect(rows).toHaveCount(1)
  await expect(older).toHaveCount(0)
  await expect(
    page.getByRole("button", { name: "delete_project", exact: true })
  ).toBeVisible()

  await search.fill("nothing like this")
  await expect(page.getByText("No Matching Audit Records")).toBeVisible()
  await search.fill("")

  await expect(page.getByText("Page 1")).toBeVisible()

  await rows.first().click()
  const dialog = page.getByRole("dialog", { name: "deploy_service" })
  await expect(dialog.getByText("Succeeded")).toBeVisible()
  await expect(dialog.getByText("Event details")).toBeVisible()
  await page.keyboard.press("Escape")

  const download = page.waitForEvent("download")
  await page.getByRole("button", { name: "Export CSV" }).click()
  expect((await download).suggestedFilename()).toMatch(/^tako-audit-trail-/)
})

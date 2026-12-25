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
test("the audit log says how far it goes and finds older entries", async ({
  page,
}) => {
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
  await expect(page.getByText("Latest 200 entries")).toBeVisible()

  const search = page.getByLabel("Search the audit log")
  await search.fill("delete_project")
  await expect(page.getByText("All 1 matching entries")).toBeVisible()
  await expect(
    page.getByRole("button", { name: "delete_project", exact: true })
  ).toBeVisible()

  await search.fill("nothing like this")
  await expect(page.getByText("No Matching Audit Records")).toBeVisible()
  await search.fill("")

  await page.getByRole("button", { name: "Show older entries" }).click()
  await expect(page.getByText("All 251 entries")).toBeVisible()

  const download = page.waitForEvent("download")
  await page.getByRole("button", { name: "Export CSV" }).click()
  expect((await download).suggestedFilename()).toMatch(/^tako-audit-trail-/)
})

import { expect, test, type Page } from "@playwright/test"

import { mockApi, MOCK_USER } from "./fixtures/mock-api"

const log = (index: number, actorId: string, target: string) => ({
  id: `aud-${index}`,
  actor: { id: actorId, name: actorId, email: "" },
  action: "deploy_service",
  targetType: "service",
  targetId: target,
  targetName: target,
  ipAddress: "",
  timestamp: "2026-01-01T00:00:00Z",
})

async function openActivity(page: Page, reply: unknown[] | null) {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/audit-logs**", (route) =>
    route.request().method() === "GET" && reply
      ? route.fulfill({ json: reply })
      : route.fulfill({ status: 500, json: { error: "database is locked" } })
  )
  await page.goto("/profile")
  await page.getByRole("button", { name: "Your Activity" }).click()
}

// #310
test("the server is asked for the entries of the signed-in user, and older ones are added", async ({
  page,
}) => {
  const mine = Array.from({ length: 60 }, (_, i) =>
    log(i, MOCK_USER.id, `mine-${i}`)
  )
  await openActivity(page, mine.slice(0, 20))
  await page.unroute("**/api/v1/audit-logs**")
  const actors: (string | null)[] = []
  await page.route("**/api/v1/audit-logs**", (route) => {
    const query = new URL(route.request().url()).searchParams
    actors.push(query.get("actorId"))
    const offset = Number(query.get("offset") ?? 0)
    return route.fulfill({
      json: mine.slice(offset, offset + Number(query.get("limit"))),
    })
  })
  await page.getByRole("button", { name: "Show Older" }).click()
  await expect(page.getByText("mine-39", { exact: true })).toBeVisible()
  await expect(page.getByText("mine-0", { exact: true })).toBeVisible()
  await expect(page.getByText("mine-40", { exact: true })).toHaveCount(0)
  expect(new Set(actors)).toEqual(new Set([MOCK_USER.id]))
})

test("no entries of the user are no activity", async ({ page }) => {
  await openActivity(page, [])
  await expect(page.getByText("No activity yet.")).toBeVisible()
})

test("an audit log that cannot be read is not shown as no activity", async ({
  page,
}) => {
  await openActivity(page, null)
  await expect(
    page.getByRole("alert").getByText("database is locked")
  ).toBeVisible()
  await expect(page.getByText("No activity yet.")).toHaveCount(0)
})

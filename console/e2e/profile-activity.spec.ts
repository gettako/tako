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
  await page.getByRole("button", { name: /Activity/ }).click()
}

const others = Array.from({ length: 199 }, (_, i) =>
  log(i, i % 2 ? "github" : "usr-other", "not-mine")
)

// #310
test("lists the signed-in user's entries even below many of other people", async ({
  page,
}) => {
  await openActivity(page, [...others, log(199, MOCK_USER.id, "mine")])
  await expect(page.getByText("mine", { exact: true })).toBeVisible()
  await expect(page.getByText("not-mine", { exact: true })).toHaveCount(0)
})

// #310: the API returns at most the latest 200 entries of everyone.
test("says how far it looked when none of the entries are the user's", async ({
  page,
}) => {
  await openActivity(page, others)
  await expect(
    page.getByText("None of the latest 199 audit log entries are yours.")
  ).toBeVisible()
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

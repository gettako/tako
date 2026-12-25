import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

const deployment = (index: number) => ({
  id: `dep-${index}`,
  serviceId: MOCK_SERVICE.id,
  commitHash: `c${index}`.padEnd(40, "0"),
  commitMessage: `release ${index}`,
  branch: "main",
  author: "budi",
  status: index === 1 ? "live" : "superseded",
  url: "",
  steps: [{ name: "Build", status: "success", logs: ["built"] }],
  durationMs: 1000,
  startedAt: "2026-01-01T00:00:00Z",
  createdAt: "2026-01-01T00:00:00Z",
})

// #425: every poll carried the whole history with its logs.
test("deployments load in pages and the logs with one deployment", async ({
  page,
}) => {
  await mockApi(page)
  const all = Array.from({ length: 25 }, (_, i) => deployment(i + 1))
  const details: string[] = []
  await page.route("**/api/v1/deployments?serviceId=*", (route) => {
    const query = new URL(route.request().url()).searchParams
    const offset = Number(query.get("offset"))
    return route.fulfill({
      json: all.slice(offset, offset + Number(query.get("limit"))),
    })
  })
  await page.route("**/api/v1/deployments/dep-*", (route) => {
    const id = route.request().url().split("/").pop()!
    details.push(id)
    return route.fulfill({
      json: {
        ...all.find((d) => d.id === id),
        logs: `[10:00:00] [Build] output of ${id}`,
      },
    })
  })
  await page.goto(
    `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}?tab=deployments`
  )
  await expect(
    page.getByRole("heading", { name: "Latest Deployments 20" })
  ).toBeVisible()
  await expect(page.getByText("release 21")).toHaveCount(0)

  await page.getByRole("button", { name: "Show older deployments" }).click()
  await expect(
    page.getByRole("heading", { name: "All Deployments 25" })
  ).toBeVisible()

  await page.getByRole("button", { name: /release 24$/ }).click()
  await page.getByRole("button", { name: "View Output" }).click()
  await expect(page.getByText("output of dep-24")).toBeVisible()
  await expect(page.getByText("output of dep-1", { exact: true })).toHaveCount(
    0
  )
  expect(new Set(details)).toEqual(new Set(["dep-1", "dep-24"]))
})

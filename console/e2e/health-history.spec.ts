import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

const ago = (hours: number) =>
  new Date(Date.now() - hours * 3_600_000).toISOString()

test("shows since when a service has been failing", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  const detail = "The container keeps restarting, exit code 137"
  const service = {
    ...MOCK_SERVICE,
    health: { state: "restarting", detail, at: ago(2) },
    containers: [
      {
        name: "web",
        state: "restarting",
        restartCount: 9,
        exitCode: 137,
        oomKilled: false,
      },
    ],
  }
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({ json: [service] })
  )
  await page.route(`**/api/v1/services/${MOCK_SERVICE.id}`, (route) =>
    route.fulfill({ json: service })
  )
  const older = [60, 50, 40].flatMap((h) => [
    { state: "down", detail: "Node worker-a is offline", at: ago(h) },
    { state: "running", at: ago(h - 1) },
  ])
  await page.route("**/health-history", (route) =>
    route.fulfill({
      json: {
        uptime24h: 91.66,
        uptime7d: 97.02,
        changes: [
          { state: "running", at: ago(200) },
          ...older,
          // #279: a state the console did not know took the whole page down.
          { state: "maintenance", at: ago(5) },
          { state: "running", at: ago(4) },
          { state: "restarting", detail, at: ago(2) },
        ],
      },
    })
  )

  await page.goto("/")
  await expect(
    page.getByRole("region", { name: "1 service with failing containers" })
  ).toContainText("restarting since")

  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  const health = page.getByRole("region", { name: "Health" })
  await expect(health.getByText("91.66% up")).toBeVisible()
  await expect(health.getByText("97.02% up")).toBeVisible()
  await expect(health.getByRole("listitem")).toHaveCount(5)
  await expect(health.getByRole("listitem").first()).toContainText(
    /Restarting.*exit code 137.*for 2h/
  )
  await expect(health.getByText("Maintenance")).toBeVisible()
  await health.getByRole("button", { name: "Show all 10 changes" }).click()
  await expect(health.getByRole("listitem")).toHaveCount(10)
  if (process.env.SHOT) await health.screenshot({ path: process.env.SHOT })
})

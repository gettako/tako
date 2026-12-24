import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

const ago = (hours: number) =>
  new Date(Date.now() - hours * 3_600_000).toISOString()

test("shows since when a service has been failing", async ({ page }) => {
  await page.clock.install()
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
  // One box an hour and one a day; the hour of the crash is not green.
  const boxes = health.locator("span[title]")
  await expect(boxes).toHaveCount(24 + 7)
  // Scrolling closes a tooltip, so the page has to rest before the pointer arrives.
  await boxes.nth(23).scrollIntoViewIfNeeded()
  await page.clock.runFor(1_000)
  await boxes.nth(23).hover()
  await expect(page.locator("[data-slot=tooltip-content]")).toContainText(
    "Restarting 1h"
  )
  // A refresh of the data moves the times, not the box under the pointer.
  const refreshed = page.waitForResponse("**/health-history")
  await page.clock.runFor(30_000)
  await refreshed
  await expect(page.locator("[data-slot=tooltip-content]")).toContainText(
    "Restarting 1h"
  )
  await page.mouse.move(0, 0)
  await health.getByRole("button", { name: "Show all 10 changes" }).click()
  await expect(health.getByRole("listitem")).toHaveCount(10)
  if (process.env.SHOT) await health.screenshot({ path: process.env.SHOT })
})

test("the three metrics show together and point at the same moment", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const asked: string[] = []
  await page.route(
    `**/api/v1/services/${MOCK_SERVICE.id}/metrics**`,
    (route) => {
      asked.push(route.request().url())
      return route.fallback()
    }
  )
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  const metrics = page.getByRole("region", {
    name: "Resource Utilization Trend",
  })
  for (const name of ["CPU", "Memory", "Network"]) {
    await expect(metrics.getByRole("heading", { name })).toBeVisible()
  }
  await metrics.locator("svg").first().hover()
  await expect(metrics.getByText(/^at \d\d:\d\d$/)).toHaveCount(3)

  await metrics.getByRole("button", { name: "24h" }).click()
  await expect.poll(() => asked.some((url) => url.includes("24h"))).toBe(true)
})

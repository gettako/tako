import { expect, test, type Page } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

const SERVICE = `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`
const PAGES = [
  "/dashboard",
  "/projects",
  `/projects/${MOCK_PROJECT.id}`,
  SERVICE,
  `${SERVICE}?tab=settings`,
  "/deployments",
  "/nodes",
  "/monitor",
  "/settings",
  "/settings?tab=git",
  "/profile?tab=security",
]

async function mock(page: Page) {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/deployments?**", (route) =>
    route.fulfill({
      json: Array.from({ length: 3 }, (_, i) => ({
        id: `d${i}`,
        serviceId: MOCK_SERVICE.id,
        serviceName: "a-service-with-a-name-that-is-far-too-long-for-a-phone",
        projectId: MOCK_PROJECT.id,
        projectName: "A project whose name does not fit in one line either",
        commitHash: "abcdef1234567890",
        branch: "main",
        message: "Release",
        status: "live",
        startedAt: "2026-01-01T00:00:00Z",
      })),
    })
  )
}

for (const [width, least] of [
  [390, 36],
  [820, 32],
  [1440, 32],
] as const) {
  test(`no button is lower than ${least}px at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 })
    await mock(page)
    for (const path of PAGES) {
      await page.goto(path)
      await expect(page.getByRole("heading").first()).toBeVisible()
      const low = await page
        .locator("main [data-slot=button]:visible")
        .evaluateAll(
          (buttons, min) =>
            buttons
              .filter((b) => (b as HTMLElement).offsetHeight < min)
              .map((b) => b.getAttribute("aria-label") ?? b.textContent),
          least
        )
      expect(low, path).toEqual([])
      const wide = await page.evaluate(
        () => document.documentElement.scrollWidth - window.innerWidth
      )
      expect(wide, path).toBeLessThanOrEqual(0)
    }
  })
}

test("a phone keeps the filters behind one button and counts them", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await mock(page)
  await page.goto(`/projects/${MOCK_PROJECT.id}`)
  const status = page.getByRole("combobox", {
    name: "Filter services by status",
  })
  await expect(page.getByLabel("Search services")).toBeVisible()
  await expect(status).toHaveCount(0)

  await page.getByRole("button", { name: "Filter", exact: true }).click()
  await status.click()
  await page.getByRole("option").nth(1).click()
  await expect(page.getByRole("button", { name: "Filter 1" })).toBeVisible()

  await page.setViewportSize({ width: 1280, height: 800 })
  await expect(page.getByRole("button", { name: /^Filter/ })).toHaveCount(0)
  await expect(status).toBeVisible()
})

test("a recent deployment takes two lines on a phone", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await mock(page)
  await page.goto("/deployments")
  const row = page.getByRole("row", { name: /a-service-with-a-name/ }).first()
  await expect(row).toBeVisible()
  expect((await row.boundingBox())!.height).toBeLessThan(72)
})

test("a phone keeps the rarer service actions in a menu", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await mock(page)
  await page.goto(SERVICE)
  await expect(page.getByRole("button", { name: "Deploy Now" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Restart" })).toHaveCount(0)
  await page.getByRole("button", { name: "More actions" }).click()
  const menu = page.getByRole("menu")
  await expect(menu.getByRole("menuitem")).toHaveText([
    "Restart",
    "Start Maintenance",
    "Stop Service",
  ])
  await expect(
    menu.getByRole("menuitem", { name: "Stop Service" })
  ).toHaveClass(/text-destructive/)
})

test("a phone picks a settings section from one list", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await mock(page)
  await page.goto("/settings")
  await page.getByRole("combobox", { name: "Settings section" }).click()
  await page.getByRole("option", { name: "Cluster Domain" }).click()
  await expect(page).toHaveURL(/domain/)
})

test("a form closes with its X alone, a deletion still offers Cancel", async ({
  page,
}) => {
  await mock(page)
  await page.goto("/projects")
  await page.getByRole("button", { name: "Create Project" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByRole("button", { name: "Cancel" })).toHaveCount(0)
  await dialog.getByRole("button", { name: "Close" }).click()
  await expect(dialog).toHaveCount(0)

  await page.goto(`/projects/${MOCK_PROJECT.id}`)
  await page
    .getByRole("button", { name: /^Actions for/ })
    .first()
    .click()
  await page.getByRole("menuitem", { name: "Delete service" }).click()
  await expect(dialog.getByRole("button", { name: "Cancel" })).toBeVisible()
})

test("a phone reads the deployment log under its stages", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await mock(page)
  const layer = "sha256:" + "0f1e2d3c".repeat(8)
  const deployment = {
    id: "d1",
    serviceId: MOCK_SERVICE.id,
    commitHash: "abcdef1",
    branch: "main",
    status: "live",
    startedAt: "2026-01-01T00:00:00Z",
    logs: `[10:00:01] [Build] ${layer}\n[10:00:02] [Build] second line`,
  }
  await page.route("**/api/v1/deployments?**", (route) =>
    route.fulfill({ json: [deployment] })
  )
  await page.route("**/api/v1/deployments/d1", (route) =>
    route.fulfill({ json: deployment })
  )
  await page.goto(`${SERVICE}?tab=deployments`)
  await page.getByRole("button", { name: "View Output" }).click()
  const line = page.getByText(layer)
  await expect(line).toBeVisible()
  // The whole width is for the message; stage and time stand above it once.
  expect((await line.boundingBox())!.width).toBeGreaterThan(290)
  await expect(page.getByText("[10:00:02]")).toBeHidden()
  await expect(page.getByText("[Build]").first()).toBeHidden()
})

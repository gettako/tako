import { expect, test } from "@playwright/test"

import { mockApi } from "../e2e/fixtures/mock-api"
import { shoot } from "./cluster"
import { STOREFRONT } from "./sample-data"

shoot([
  {
    name: "dashboard",
    path: "/dashboard",
    ready: (page) =>
      expect(page.getByText("frankfurt-1").first()).toBeVisible(),
  },
  {
    name: "topology",
    path: "/nodes",
    ready: (page) =>
      expect(page.getByRole("region", { name: "tokyo-1" })).toBeVisible(),
  },
  {
    name: "service",
    path: `/projects/shop/services/${STOREFRONT}`,
    ready: (page) => expect(page.getByText("100% up").first()).toBeVisible(),
  },
  {
    name: "node",
    path: "/nodes/jakarta-1",
    ready: (page) => expect(page.getByText("CPU").first()).toBeVisible(),
  },
  {
    name: "monitor",
    path: "/monitor",
    ready: (page) =>
      expect(page.getByText("Cluster CPU Utilization")).toBeVisible(),
  },
  {
    name: "live",
    path: "/live",
    // The newest requests are on their way over the map by then.
    ready: async (page) => {
      await expect(page.getByText("5/5 online")).toBeVisible()
      await page.waitForTimeout(2_500)
    },
  },
  {
    name: "fugu",
    path: "/fugu",
    ready: (page) => expect(page.getByText("GET /.env").first()).toBeVisible(),
  },
])

for (const theme of ["light", "dark"] as const) {
  test(`login, ${theme}`, async ({ page }, { project }) => {
    await page.emulateMedia({ colorScheme: theme, reducedMotion: "reduce" })
    await mockApi(page, { authenticated: false })
    await page.goto("/login")
    await expect(page.getByLabel("Email")).toBeVisible()
    await page.screenshot({
      path: `screenshots/output/${project.name}/login-${theme}.png`,
    })
  })
}

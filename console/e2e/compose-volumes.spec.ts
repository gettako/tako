import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

// #358
test("a Compose service lists what its containers mount", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  const service = {
    ...MOCK_SERVICE,
    type: "compose",
    composeFile: "services:\n  db:\n    image: mysql:8\n",
  }
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({ json: [service] })
  )
  await page.route(`**/api/v1/services/${MOCK_SERVICE.id}`, (route) =>
    route.fulfill({ json: service })
  )
  let offline = true
  await page.route(`**/api/v1/services/${MOCK_SERVICE.id}/volumes`, (route) =>
    offline
      ? route.fulfill({ status: 502, json: { error: "node is offline" } })
      : route.fulfill({
          json: [
            {
              service: "db",
              type: "volume",
              name: "shop_db",
              target: "/var/lib/mysql",
              sizeBytes: 3 * 1024 * 1024,
            },
            {
              service: "db",
              type: "volume",
              name: "shop_logs",
              target: "/logs",
            },
            {
              service: "web",
              type: "bind",
              name: "/srv/conf",
              target: "/conf",
            },
          ],
        })
  )
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  const volumes = page.getByRole("region", { name: "Volumes" })
  await expect(volumes.getByRole("alert")).toContainText("node is offline")
  await expect(volumes.getByText("mount no volumes")).toHaveCount(0)

  offline = false
  await volumes.getByRole("button", { name: "Retry" }).click()
  await expect(
    volumes.getByRole("row", { name: "shop_db db /var/lib/mysql 3.0 MB" })
  ).toBeVisible()
  await expect(
    volumes.getByRole("row", { name: "shop_logs db /logs Unknown" })
  ).toBeVisible()
  await expect(volumes.getByText("/srv/conf")).toBeVisible()
})

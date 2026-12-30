import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

test("shows which compose file an empty path stands for", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  const service = {
    ...MOCK_SERVICE,
    type: "compose",
    image: "",
    repository: "https://github.com/acme/shop.git",
    dockerfile: "",
    lastDeployment: {
      id: "dep-1",
      serviceId: MOCK_SERVICE.id,
      status: "live",
      logs: "[10:00:00] [Build] Using compose.yaml from the repository\n",
      createdAt: "2026-12-22T00:00:00Z",
    },
  }
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({ json: [service] })
  )
  await page.route(`**/api/v1/services/${MOCK_SERVICE.id}`, (route) =>
    route.fulfill({ json: service })
  )
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  // The file is in the repository, so there is nothing to edit in a tab.
  const tab = page.getByRole("button", { name: "Docker Compose" })
  await page.getByRole("button", { name: "Service settings" }).click()
  await expect(tab).toHaveCount(0)

  const hint = page.getByText("The last deploy used compose.yaml.")
  await expect(hint).toBeVisible()
  await page.getByPlaceholder("docker-compose.yml").fill("compose.infra.yaml")
  await expect(hint).toHaveCount(0)

  await page.getByRole("link", { name: "Write the file here instead" }).click()
  await expect(tab).toBeVisible()
  await expect(
    page.getByText("Compose file: auto-detected in the repository")
  ).toBeVisible()
})

import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

test("a service with an SSH address shows its deploy key and rotates it (#623)", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const service = {
    ...MOCK_SERVICE,
    type: "app",
    status: "not_deployed",
    repository: "git@gitlab.com:acme/web.git",
  }
  await page.route("**/api/v1/projects/**/services", (route) =>
    route.fulfill({ json: [service] })
  )
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({ json: [service] })
  )
  await page.route(`**/api/v1/services/${service.id}`, (route) =>
    route.fulfill({ json: service })
  )
  const key = {
    publicKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFirst tako",
    createdAt: "2026-12-31T00:00:00Z",
  }
  await page.route("**/api/v1/services/*/deploy-key", (route, request) => {
    if (request.method() === "POST") {
      key.publicKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAISecond tako"
    }
    return route.fulfill({ json: { key } })
  })

  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${service.id}`)
  await expect(page.getByText("AAAAIFirst tako")).toBeVisible()

  await page.getByRole("button", { name: /^Service Settings$/i }).click()
  await page.getByRole("button", { name: "Rotate Key" }).click()
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Rotate Key" })
    .click()
  await expect(page.getByText("AAAAISecond tako")).toBeVisible()
})

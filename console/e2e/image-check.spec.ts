import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

test("checks an image service for an update and says why a check failed", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })

  const service: Record<string, unknown> = {
    ...MOCK_SERVICE,
    type: "image",
    repository: "",
    branch: "",
    image: "ghcr.io/acme/vault:1",
  }
  const json = (body: unknown) => ({
    status: 200,
    contentType: "application/json",
    body: JSON.stringify(body),
  })
  await page.route("**/api/v1/services", (route) =>
    route.fulfill(json([service]))
  )
  await page.route(`**/api/v1/services/${MOCK_SERVICE.id}`, (route) =>
    route.fulfill(json(service))
  )
  await page.route(`**/api/v1/projects/${MOCK_PROJECT.id}`, (route) =>
    route.fulfill(json(MOCK_PROJECT))
  )
  let answer: Record<string, unknown> = {
    updateAvailable: false,
    error: "unauthorized: authentication required",
  }
  await page.route("**/image-check", (route) => {
    service.imageCheck = {
      image: service.image,
      checkedAt: new Date().toISOString(),
      ...answer,
    }
    return route.fulfill(json(service.imageCheck))
  })

  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  const check = page.getByRole("button", { name: "Check for update" })
  await check.click()
  await expect(
    page.getByText(/Check failed: unauthorized: authentication required/)
  ).toBeVisible()

  answer = { updateAvailable: true }
  await check.click()
  await expect(
    page.getByText(/Update available, deploy to install/)
  ).toBeVisible()

  await page.goto(`/projects/${MOCK_PROJECT.id}`)
  await expect(
    page.getByText(/Update available, checked/).first()
  ).toBeVisible()
})

import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

const OTHER = {
  ...MOCK_PROJECT,
  id: "project-2",
  name: "Internal tools",
  slug: "internal-tools",
  servicesCount: 0,
  healthyServicesCount: 0,
}

test("moves a service to another project after showing the variable changes", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/projects", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([MOCK_PROJECT, OTHER]),
    })
  )

  let moved: unknown = null
  await page.route(
    `**/api/v1/services/${MOCK_SERVICE.id}/move-preview**`,
    (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          fromProjectId: MOCK_PROJECT.id,
          toProjectId: OTHER.id,
          gained: ["SENTRY_DSN"],
          lost: ["STRIPE_KEY"],
          changed: [],
        }),
      })
  )
  await page.route(
    `**/api/v1/services/${MOCK_SERVICE.id}/move`,
    (route, req) => {
      moved = req.postDataJSON()
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ ...MOCK_SERVICE, projectId: OTHER.id }),
      })
    }
  )

  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  await page.getByRole("button", { name: "Service Settings" }).click()
  await page
    .getByRole("button", { name: /Danger Zone/i })
    .first()
    .click()
  await page.getByRole("button", { name: "Move service" }).first().click()

  const dialog = page.getByRole("dialog")
  await expect(
    dialog.getByRole("button", { name: "Move service" })
  ).toBeDisabled()

  await dialog.getByRole("combobox", { name: "Target project" }).click()
  await page.getByRole("option", { name: /Internal tools/ }).click()

  await expect(dialog.getByText("SENTRY_DSN")).toBeVisible()
  await expect(dialog.getByText("STRIPE_KEY")).toBeVisible()

  await dialog.getByRole("button", { name: "Move service" }).click()
  await expect.poll(() => moved).toEqual({ projectId: OTHER.id })
  await expect(page).toHaveURL(
    new RegExp(`/projects/${OTHER.id}/services/${MOCK_SERVICE.id}`)
  )
})

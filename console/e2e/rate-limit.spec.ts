import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

test("limits the requests to a service and lifts the limit again", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  let stored = { average: 0, burst: 0 }
  let refuse = true
  await page.route(
    `**/api/v1/services/${MOCK_SERVICE.id}/rate-limit`,
    (route) => {
      if (route.request().method() === "PUT") {
        if (refuse) {
          refuse = false
          return route.fulfill({
            status: 502,
            json: { error: "Nothing was changed: update the node first" },
          })
        }
        stored = route.request().postDataJSON()
      }
      return route.fulfill({ json: stored })
    }
  )
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  await page.getByRole("button", { name: "Service Settings" }).click()
  await page
    .getByRole("button", { name: /Domains & Routing/ })
    .first()
    .click()

  const panel = page.locator("form", {
    has: page.getByRole("heading", { name: "Rate limit" }),
  })
  const save = panel.getByRole("button", { name: "Save" })
  await expect(save).toBeDisabled()
  await expect(panel.getByLabel("Burst")).toHaveCount(0)
  await panel.getByText("On", { exact: true }).click()
  await expect(panel.getByLabel("Requests per second")).toHaveValue("50")
  await panel.getByLabel("Requests per second").fill("20")

  await save.click()
  await expect(panel.getByRole("alert")).toHaveText(/update the node first/)
  await save.click()
  await expect(save).toBeDisabled()
  expect(stored).toEqual({ average: 20, burst: 100 })

  await panel.getByText("Off", { exact: true }).click()
  await save.click()
  await expect(save).toBeDisabled()
  expect(stored).toEqual({ average: 0, burst: 0 })
})

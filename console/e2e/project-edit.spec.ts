import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT } from "./fixtures/mock-api"

test("a project can be edited and a slug conflict shows the server message", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })

  const bodies: unknown[] = []
  let calls = 0
  await page.route(`**/api/v1/projects/${MOCK_PROJECT.id}`, async (route) => {
    if (route.request().method() !== "PATCH") return route.fallback()
    bodies.push(route.request().postDataJSON())
    calls++
    if (calls === 1) {
      return route.fulfill({
        status: 409,
        contentType: "application/json",
        body: JSON.stringify({
          error: "project with this slug already exists",
        }),
      })
    }
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ ...MOCK_PROJECT, name: "Renamed" }),
    })
  })

  await page.goto("/projects")
  await page.getByRole("button", { name: "Edit project" }).first().click()

  const dialog = page.getByRole("dialog")
  const nameInput = dialog.locator("input").first()
  await expect(nameInput).toHaveValue(MOCK_PROJECT.name)
  await nameInput.fill("Renamed")
  await dialog.getByRole("button", { name: "Save" }).click()

  await expect(
    dialog.getByText("project with this slug already exists")
  ).toBeVisible()

  await dialog.getByRole("button", { name: "Save" }).click()
  await expect(dialog).toBeHidden()
  expect(bodies).toHaveLength(2)
  expect(bodies[1]).toMatchObject({ name: "Renamed", slug: MOCK_PROJECT.slug })
})

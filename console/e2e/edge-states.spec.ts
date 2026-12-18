import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

test.describe("Edge states, validation, and HTTP error responses", () => {
  test("shows empty state on Projects when none exist and validates Create Project form", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    let postCalls = 0
    await page.route("**/api/v1/projects", (route, request) => {
      if (request.method() === "POST") {
        postCalls += 1
        return route.fulfill({
          status: 201,
          contentType: "application/json",
          body: "{}",
        })
      }
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: "[]",
      })
    })

    await page.goto("/projects")
    await expect(page.getByText("No Projects Configured")).toBeVisible()

    // Open Create Project modal and submit empty -> client validation blocks POST
    await page.getByRole("button", { name: "Create First Project" }).click()
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Create Project" })
      .click()
    expect(postCalls).toBe(0)
  })

  test("handles 500 error on Projects list without crashing", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })
    await page.route("**/api/v1/projects", (route) =>
      route.fulfill({
        status: 500,
        contentType: "application/json",
        body: JSON.stringify({ error: "Internal Server Error" }),
      })
    )

    await page.goto("/projects")
    await expect(page.getByText("Control plane unavailable")).toBeVisible()
    await expect(page.getByText("Internal Server Error")).toBeVisible()
  })

  test("redirects to /login when an authenticated API call returns 401", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: false })
    await page.goto("/projects")
    await expect(page).toHaveURL(/\/login/)
  })
})

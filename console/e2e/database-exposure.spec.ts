import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

test.describe("Database publishToHost default and connectionString reveal (#25)", () => {
  test("shows Private / Localhost badge and reveals unmasked connectionString from GET /services/{id}", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    const dbListService = {
      ...MOCK_SERVICE,
      id: "service-db-1",
      name: "primary-redis",
      slug: "primary-redis",
      databaseType: "redis",
      databaseVersion: "7",
      connectionString: "redis://:********@127.0.0.1:6379",
      publishToHost: false,
      ports: [6379],
    }

    await page.route("**/api/v1/services", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify([dbListService]),
      })
    )

    await page.route("**/api/v1/services/service-db-1", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          ...dbListService,
          connectionString: "redis://:s3cr3t-redis-pass@127.0.0.1:6379",
        }),
      })
    )

    await page.goto(
      `/projects/${MOCK_PROJECT.id}/services/${dbListService.id}`
    )

    await expect(page.getByText("Private / Localhost")).toBeVisible()
    await expect(
      page.getByText("redis://:********@127.0.0.1:6379")
    ).toBeVisible()

    // Click Reveal -> fetches GET /services/{id} and displays unmasked credential
    await page.getByRole("button", { name: "Reveal" }).click()
    await expect(
      page.getByText("redis://:s3cr3t-redis-pass@127.0.0.1:6379")
    ).toBeVisible()

    // Click Hide -> returns to masked string
    await page.getByRole("button", { name: "Hide" }).click()
    await expect(
      page.getByText("redis://:********@127.0.0.1:6379")
    ).toBeVisible()
  })
})

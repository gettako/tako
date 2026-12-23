import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

test.describe("Database publishToHost default and masked connectionString (#25)", () => {
  test("shows Private / Localhost badge and a connectionString that cannot be revealed", async ({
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
      connectionString: "redis://default:********@127.0.0.1:6379",
      internalConnectionString:
        "redis://default:********@tako-app-primary-redis:6379",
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

    await page.goto(`/projects/${MOCK_PROJECT.id}/services/${dbListService.id}`)

    await expect(page.getByText("Private / Localhost")).toBeVisible()
    await expect(
      page.getByText("redis://default:********@127.0.0.1:6379")
    ).toBeVisible()
    await expect(
      page.getByText("redis://default:********@tako-app-primary-redis:6379")
    ).toBeVisible()
    await expect(page.getByRole("button", { name: "Reveal" })).toHaveCount(0)
  })
})

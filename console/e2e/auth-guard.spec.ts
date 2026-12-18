import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

test.describe("Auth guard", () => {
  for (const path of [
    "/dashboard",
    "/projects",
    "/nodes",
    "/settings",
    "/profile",
  ]) {
    test(`unauthenticated visit to ${path} redirects to /login`, async ({
      page,
    }) => {
      await mockApi(page, { authenticated: false })
      await page.goto(path)
      await expect(page).toHaveURL(/\/login$/)
    })
  }
})

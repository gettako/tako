import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

test("the head of a service opens and copies its domains", async ({
  page,
  context,
}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"])
  await mockApi(page, { authenticated: true })
  const domains = ["shop.example.com", "www.example.com", "old.example.com"]
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({ json: [{ ...MOCK_SERVICE, domains }] })
  )
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)

  const clipboard = () => page.evaluate(() => navigator.clipboard.readText())
  await expect(
    page.getByRole("link", { name: "shop.example.com" })
  ).toHaveAttribute("href", "https://shop.example.com")
  await page.getByRole("button", { name: "Copy address" }).click()
  await expect.poll(clipboard).toBe("https://shop.example.com")

  await page.getByRole("button", { name: "2 more domains" }).click()
  await page.getByRole("menuitem", { name: "old.example.com" }).click()
  await expect.poll(clipboard).toBe("https://old.example.com")
})
